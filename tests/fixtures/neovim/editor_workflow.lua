vim.g.mapleader = " "
require("config.options")
require("config.keymaps")
require("config.autocmds")

local function plugin_spec(module, repository)
  for _, spec in ipairs(require(module)) do
    if spec[1] == repository then
      return spec
    end
  end
end

local function plugin_key(module, repository, lhs)
  local spec = plugin_spec(module, repository)
  for _, key in ipairs(spec and spec.keys or {}) do
    if key[1] == lhs then
      return key[2]
    end
  end
end

local tree = assert(plugin_spec("plugins.ui", "nvim-tree/nvim-tree.lua"), "nvim-tree spec is missing")
assert(type(tree.opts.view.width) == "function", "NvimTree width is not a function")
local original_columns = vim.o.columns
local widths = {}
for _, columns in ipairs({ 60, 100, 200 }) do
  vim.o.columns = columns
  local width = tree.opts.view.width()
  assert(width > 0 and width < columns and width == math.floor(width), "NvimTree width must fit the viewport")
  widths[#widths + 1] = width
end
assert(widths[1] <= widths[2] and widths[2] <= widths[3] and widths[1] < widths[3],
  "NvimTree width must adapt as the viewport grows")
vim.o.columns = original_columns
assert(type(tree.opts.on_attach) == "function", "NvimTree does not preserve window navigation mappings")
assert(
  plugin_key("plugins.ui", "nvim-tree/nvim-tree.lua", "<leader>E") == "<cmd>NvimTreeFindFile!<CR>",
  "current-file tree mapping does not update the tree root"
)

-- Intercept launches so the shortcut never opens a real desktop during tests.
do
  local system, has = vim.system, vim.fn.has
  local platform, launch
  vim.fn.has = function(name)
    if name == "mac" or name == "wsl" or name == "win32" then return name == platform and 1 or 0 end
    return has(name)
  end
  vim.system = function(cmd, opts) launch = { cmd, opts.cwd } end
  local function check(os, opener, dir)
    platform, launch = os, nil
    local open = assert(vim.fn.maparg("<Space>o", "n", false, true).callback, "missing folder shortcut")
    open()
    assert(vim.deep_equal(launch, { { opener, "." }, dir }), os .. " folder launch: " .. vim.inspect(launch))
  end
  check("linux", "xdg-open", vim.fn.getcwd())
  local dir = vim.fn.getcwd() .. "/한글 & spaces"
  vim.api.nvim_buf_set_name(0, dir .. "/file.txt")
  check("mac", "open", dir)
  check("wsl", "explorer.exe", dir)
  vim.bo.buftype = "nofile"
  check("win32", "explorer.exe", vim.fn.getcwd())
  vim.bo.buftype = ""
  vim.api.nvim_buf_set_name(0, "")
  vim.system, vim.fn.has = system, has
end

local rainbow = assert(
  plugin_spec("plugins.editor", "HiPhish/rainbow-delimiters.nvim"),
  "rainbow-delimiters spec is missing"
)
assert(
  vim.deep_equal(rainbow.event, { "BufReadPre", "BufNewFile" }),
  "rainbow-delimiters loads after the initial FileType event"
)

rainbow.init()
local rainbow_enabled = vim.g.rainbow_delimiters.condition
local function scratch(lines)
  local buf = vim.api.nvim_create_buf(false, true)
  vim.api.nvim_buf_set_lines(buf, 0, -1, false, lines)
  return buf
end
local long_file = {}
for index = 1, 5001 do
  long_file[index] = "x = f(a[" .. index .. "])"
end
assert(rainbow_enabled(scratch({ "local x = { f(1) }" })), "rainbow-delimiters is off for an ordinary file")
assert(not rainbow_enabled(scratch(long_file)), "rainbow-delimiters stays on beyond 5,000 lines")
assert(not rainbow_enabled(scratch({ string.rep("[1,{}],", 100) })), "rainbow-delimiters stays on for minified text")

local listchars = vim.opt.listchars:get()
assert(listchars.tab == "  " and listchars.nbsp == "␣", "tabs or non-breaking spaces are not listed: " .. vim.inspect(listchars))
assert(vim.opt.fileencodings:get()[1] == "ucs-bom", "byte order marks are not detected first")

-- Neovim 0.13 refreshes current-line virtual text only on CursorHold.
assert(vim.diagnostic.config().virtual_text.current_line and vim.o.updatetime <= 250,
  "current-line diagnostics should appear within a short pause")

local cursors = vim.api.nvim_create_namespace("nvim.multicursor")
local function cursor_count()
  return #vim.api.nvim_buf_get_extmarks(0, cursors, 0, -1, {})
end
vim.api.nvim_feedkeys("Q", "xt", false)
assert(cursor_count() == 1, "Q did not place a multicursor")
vim.api.nvim_feedkeys(vim.keycode("<Esc>"), "xt", false)
assert(cursor_count() == 0, "Escape did not clear multicursors")
vim.api.nvim_feedkeys("gQ", "xt", false)
assert(cursor_count() == 1, "gQ did not restore multicursors")
vim.api.nvim_feedkeys(vim.keycode("<Esc>"), "xt", false)

assert(vim.fn.maparg("<Space>w", "n") == "", "window prefix must not enter resize mode by itself")
local function resize(keys)
  vim.api.nvim_feedkeys(vim.keycode("<Space>wr" .. keys .. "<Esc>"), "xt", false)
end
vim.o.columns, vim.o.lines = 160, 50
vim.cmd.vsplit()
local right = vim.api.nvim_get_current_win()
vim.api.nvim_feedkeys(vim.keycode("<C-h><C-l>"), "xt", false)
assert(vim.api.nvim_get_current_win() == right, "Ctrl-L did not return to the right window")
vim.cmd.split()
vim.cmd.wincmd("h")
vim.cmd.split()
for _, target in ipairs(vim.api.nvim_tabpage_list_wins(0)) do
  vim.api.nvim_set_current_win(target)
  local row, col = unpack(vim.api.nvim_win_get_position(target))
  local width, height = vim.api.nvim_win_get_width(target), vim.api.nvim_win_get_height(target)
  resize("hh")
  assert(vim.api.nvim_win_get_width(target) == width + (col == 0 and -10 or 10), "h did not move the border left")
  resize("ll")
  assert(vim.api.nvim_win_get_width(target) == width, "l did not move the border right")
  resize("k")
  assert(vim.api.nvim_win_get_height(target) == height + (row == 0 and -2 or 2), "k did not move the border up")
  resize("j")
  assert(vim.api.nvim_win_get_height(target) == height, "j did not move the border down")
  assert(vim.api.nvim_get_current_win() == target, "resizing moved focus")
end
vim.cmd.only()
local width, height, cmdheight = vim.api.nvim_win_get_width(0), vim.api.nvim_win_get_height(0), vim.o.cmdheight
resize("hjkl")
assert(vim.api.nvim_win_get_width(0) == width and vim.api.nvim_win_get_height(0) == height,
  "resizing a single window changed its dimensions")
assert(vim.o.cmdheight == cmdheight, "resizing changed the command-line height")

local snacks = assert(plugin_spec("plugins.ui", "folke/snacks.nvim"), "snacks spec is missing")
for _, lhs in ipairs({ "<leader>fw", "<leader>fk", "<leader>fc", "<leader>fo", "<leader>fu", "<leader>tt" }) do
  assert(plugin_key("plugins.ui", "folke/snacks.nvim", lhs), "missing snacks keymap: " .. lhs)
end
for _, lhs in ipairs({ "]r", "[r" }) do
  assert(not plugin_key("plugins.ui", "folke/snacks.nvim", lhs), "reference jump must stay buffer-local: " .. lhs)
end
assert(snacks.opts.words and snacks.opts.words.enabled == true, "snacks.words is not enabled")
assert(vim.deep_equal(snacks.opts.words.modes, { "n" }), "snacks.words must run in Normal mode only")
local code_buf = vim.api.nvim_create_buf(false, false)
assert(snacks.opts.words.filter(code_buf), "snacks.words filter disabled normal buffer")
vim.bo[code_buf].filetype = "bigfile"
assert(not snacks.opts.words.filter(code_buf), "snacks.words filter allowed bigfile")
vim.api.nvim_buf_delete(code_buf, { force = true })

local lualine = assert(plugin_spec("plugins.ui", "nvim-lualine/lualine.nvim"), "lualine spec is missing")
local found_filename = false
for _, component in ipairs(lualine.opts.sections.lualine_c) do
  if type(component) == "table" and component[1] == "filename" then
    assert(component.path == 1, "lualine filename path must be 1, got " .. tostring(component.path))
    assert(component.shorting_target == 0, "lualine shorting_target must be 0 to keep UTF-8 paths intact")
    found_filename = true
  end
end
assert(found_filename, "lualine filename component missing")

assert(vim.fn.maparg("[e", "n") ~= "", "missing [e error jump")
assert(vim.fn.maparg("]e", "n") ~= "", "missing ]e error jump")

-- Line movement in Normal and Visual modes: preserve indent, selection, and typeahead.
local move_buf = vim.api.nvim_create_buf(false, true)
vim.api.nvim_set_current_buf(move_buf)
vim.api.nvim_buf_set_lines(move_buf, 0, -1, false, { "  one", "  two", "  three", "  four" })
vim.api.nvim_win_set_cursor(0, { 2, 3 })
vim.api.nvim_feedkeys(vim.keycode("<A-j>"), "xt", false)
assert(vim.deep_equal(vim.api.nvim_buf_get_lines(move_buf, 0, -1, false), { "  one", "  three", "  two", "  four" }), "Alt-j failed")
assert(vim.api.nvim_win_get_cursor(0)[2] == 3, "Alt-j did not preserve column")
vim.api.nvim_feedkeys(vim.keycode("5<A-j>"), "xt", false)
assert(vim.deep_equal(vim.api.nvim_buf_get_lines(move_buf, 0, -1, false), { "  one", "  three", "  four", "  two" }), "Alt-j boundary failed")
vim.api.nvim_feedkeys(vim.keycode("10<A-k>"), "xt", false)
assert(vim.deep_equal(vim.api.nvim_buf_get_lines(move_buf, 0, -1, false), { "  two", "  one", "  three", "  four" }), "Alt-k boundary failed")
vim.api.nvim_feedkeys(vim.keycode("<A-k>"), "xt", false)
assert(vim.deep_equal(vim.api.nvim_buf_get_lines(move_buf, 0, -1, false), { "  two", "  one", "  three", "  four" }), "Alt-k at first line changed buffer")

-- Queued keys after Visual <A-j> must operate on the moved selection, not ahead of it.
vim.api.nvim_buf_set_lines(move_buf, 0, -1, false, { "alpha", "bravo", "charlie", "delta" })
vim.api.nvim_win_set_cursor(0, { 2, 0 })
vim.api.nvim_feedkeys(vim.keycode("Vj<A-j>x"), "xt", false)
assert(vim.deep_equal(vim.api.nvim_buf_get_lines(move_buf, 0, -1, false), { "alpha", "delta" }), "queued key after Visual Alt-j acted on wrong lines")

-- Charwise and reverse blockwise Visual selections preserve columns, direction, and mode.
vim.api.nvim_buf_set_lines(move_buf, 0, -1, false, { "  1234", "  abcd", "  wxyz", "  5678" })
vim.api.nvim_win_set_cursor(0, { 2, 2 })
vim.api.nvim_feedkeys(vim.keycode("vjll<A-j>"), "xt", false)
assert(vim.api.nvim_get_mode().mode == "v", "charwise visual mode lost")
assert(vim.fn.line("v") == 3 and vim.fn.col("v") == 3 and vim.fn.line(".") == 4 and vim.fn.col(".") == 5,
  "charwise visual endpoints shifted")
vim.api.nvim_feedkeys(vim.keycode("<Esc>"), "xt", false)

vim.api.nvim_win_set_cursor(0, { 3, 4 })
vim.api.nvim_feedkeys(vim.keycode("<C-v>khh<A-k>"), "xt", false)
assert(vim.api.nvim_get_mode().mode == "\22", "blockwise visual mode lost")
assert(vim.fn.line("v") == 2 and vim.fn.col("v") == 5 and vim.fn.line(".") == 1 and vim.fn.col(".") == 3,
  "reverse blockwise visual endpoints shifted")
vim.api.nvim_feedkeys(vim.keycode("<Esc>"), "xt", false)

-- q closes help and quickfix buffers without affecting ordinary buffers.
for _, ft in ipairs({ "help", "qf" }) do
  local aux = vim.api.nvim_create_buf(false, true)
  vim.api.nvim_set_current_buf(aux)
  vim.bo[aux].filetype = ft
  assert(vim.fn.maparg("q", "n", false, true).buffer == 1, "missing q close mapping for " .. ft)
end

-- LspAttach adds capability-gated F2, grr/gri/grt, <leader>uh, and ]r/[r mappings.
local orig_get_client = vim.lsp.get_client_by_id
local lsp_buf = vim.api.nvim_create_buf(false, true)
vim.api.nvim_set_current_buf(lsp_buf)
local supported = {
  ["textDocument/rename"] = true,
  ["textDocument/references"] = true,
  ["textDocument/implementation"] = true,
  ["textDocument/typeDefinition"] = true,
  ["textDocument/inlayHint"] = true,
  ["textDocument/documentHighlight"] = true,
}
local seen_bufnrs = {}
vim.lsp.get_client_by_id = function()
  return {
    supports_method = function(_, method, bufnr)
      seen_bufnrs[#seen_bufnrs + 1] = bufnr
      return supported[method] == true
    end,
  }
end
vim.api.nvim_exec_autocmds("LspAttach", {
  group = "UserLspKeymaps",
  buf = lsp_buf,
  data = { client_id = 1 },
})
for _, bufnr in ipairs(seen_bufnrs) do
  assert(bufnr == lsp_buf, "supports_method did not receive args.buf")
end
for _, lhs in ipairs({ "<F2>", "grr", "gri", "grt", "<Space>uh", "]r", "[r" }) do
  assert(vim.fn.maparg(lhs, "n", false, true).buffer == 1, "missing LspAttach mapping: " .. lhs)
end
local unsupported_buf = vim.api.nvim_create_buf(false, true)
vim.api.nvim_set_current_buf(unsupported_buf)
supported = {}
vim.api.nvim_exec_autocmds("LspAttach", {
  group = "UserLspKeymaps",
  buf = unsupported_buf,
  data = { client_id = 2 },
})
for _, lhs in ipairs({ "<F2>", "grr", "gri", "grt", "<Space>uh", "]r", "[r" }) do
  assert(vim.fn.maparg(lhs, "n", false, true).buffer ~= 1, "unexpected mapping for unsupported method: " .. lhs)
end
vim.lsp.get_client_by_id = orig_get_client

print("editor workflows: OK")
