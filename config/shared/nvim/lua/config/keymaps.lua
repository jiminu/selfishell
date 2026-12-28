local map = vim.keymap.set

-- Ctrl-L is window navigation here. Keep Neovim's multicursor clear on Esc.
local clear_cursors = 'call nvim_buf_clear_namespace(0, nvim_create_namespace("nvim.multicursor"), 0, -1)'
map("n", "<Esc>", "<cmd>nohlsearch<Bar>" .. clear_cursors .. "<CR>", {
  silent = true,
  desc = "Clear search highlight and multicursors",
})

-- Window navigation. Plugin buffers that bind these keys delete their
-- bindings instead of remapping, so an overridden global mapping still applies.
for lhs, mapping in pairs({
  ["<C-h>"] = { "<C-W>h", "Go to left window" },
  ["<C-j>"] = { "<C-W>j", "Go to lower window" },
  ["<C-k>"] = { "<C-W>k", "Go to upper window" },
  ["<C-l>"] = { "<C-W>l", "Go to right window" },
}) do
  map("n", lhs, mapping[1], { desc = mapping[2], silent = true })
end

map("n", "<leader>wr", function()
  local function move_border(horizontal, offset)
    local win = vim.fn.winnr()
    -- Prefer the right/bottom border. At the screen edge, move the shared
    -- left/top border instead, keeping the same on-screen direction.
    if vim.fn.winnr(horizontal and "l" or "j") == win then
      local adjacent = vim.fn.winnr(horizontal and "h" or "k")
      if adjacent == win then return end
      win = adjacent
    end
    if horizontal then
      vim.fn.win_move_separator(win, offset)
    else
      vim.fn.win_move_statusline(win, offset)
    end
  end
  local commands = {
    h = function() move_border(true, -5) end,
    l = function() move_border(true, 5) end,
    k = function() move_border(false, -2) end,
    j = function() move_border(false, 2) end,
    ["="] = function() vim.cmd("wincmd =") end,
  }
  local hint = "Resize: h/l left/right 5 | k/j up/down 2 | = equalize | Esc done"
  while true do
    -- Leave room for 'showcmd' and the last cell to avoid a hit-enter prompt.
    local available = math.max(0, vim.o.columns - 12)
    vim.api.nvim_echo({ { hint:sub(1, available), "ModeMsg" } }, false, {})
    vim.cmd.redraw()
    local ok, key = pcall(vim.fn.getcharstr)
    if not ok or not commands[key] then
      vim.api.nvim_echo({ { "" } }, false, {})
      if ok and key ~= vim.keycode("<Esc>") then
        -- Replay only the exit key, ahead of any remaining input. A ':' or
        -- window navigation key should perform its ordinary mapped action.
        vim.api.nvim_feedkeys(key, "mi", false)
      end
      return
    end
    commands[key]()
  end
end, { desc = "Resize windows", silent = true })

-- In Markdown previews, wrapping also fits wide table cells to the window.
map("n", "<leader>uw", "<cmd>setlocal wrap!<CR>", {
  silent = true,
  desc = "Toggle line wrap",
})
-- Without a count, move by screen line so wrapped prose is reachable; 5j
-- still counts real lines.
map({ "n", "x" }, "j", "v:count == 0 ? 'gj' : 'j'", { expr = true, silent = true, desc = "Down" })
map({ "n", "x" }, "k", "v:count == 0 ? 'gk' : 'k'", { expr = true, silent = true, desc = "Up" })

map("n", "<leader>o", function()
  local file = vim.api.nvim_buf_get_name(0)
  local dir = vim.fn.getcwd()
  if vim.bo.buftype == "" and file ~= "" and not file:match("^%a[%w+.-]*://") then
    dir = vim.fs.dirname(file)
  end

  local explorer = vim.fn.has("wsl") == 1 or vim.fn.has("win32") == 1
  local opener = explorer and "explorer.exe" or vim.fn.has("mac") == 1 and "open" or "xdg-open"
  local function on_exit(result)
    -- Explorer can exit with code 1 even when the folder opened.
    if result.code ~= 0 and not (explorer and result.code == 1) then
      vim.notify("Could not open " .. dir .. " with " .. opener, vim.log.levels.WARN)
    end
  end
  -- Let WSL translate the working directory for Explorer, including Linux paths.
  local opts = { cwd = dir, detach = true }
  local ok, err = pcall(vim.system, { opener, "." }, opts, vim.schedule_wrap(on_exit))
  if not ok then vim.notify(tostring(err), vim.log.levels.WARN) end
end, { desc = "Open folder in system file manager" })

-- Buffer management: deferred to call time since Snacks isn't guaranteed to
-- be loaded yet when this module is evaluated.
map("n", "<leader>bd", function()
  Snacks.bufdelete()
end, {
  silent = true,
  desc = "Delete buffer",
})

map("x", "<", "<gv", {
  desc = "Indent left and reselect",
})
map("x", ">", ">gv", {
  desc = "Indent right and reselect",
})

local function move_lines(dir)
  local count = vim.v.count1
  local mode = vim.api.nvim_get_mode().mode
  local last = vim.api.nvim_buf_line_count(0)
  if mode == "n" then
    local cur = vim.fn.line(".")
    local col = vim.api.nvim_win_get_cursor(0)[2]
    local dest = dir > 0 and math.min(last, cur + count) or math.max(1, cur - count)
    if dest == cur then
      return
    end
    vim.cmd(string.format("silent keepjumps %dmove %d", cur, dir > 0 and dest or (dest - 1)))
    vim.api.nvim_win_set_cursor(0, { dest, col })
    return
  end

  local v_pos = vim.fn.getpos("v")
  local c_pos = vim.fn.getpos(".")
  local start_line = math.min(v_pos[2], c_pos[2])
  local end_line = math.max(v_pos[2], c_pos[2])
  local step = dir > 0 and math.min(count, last - end_line) or math.min(count, start_line - 1)
  if step <= 0 then
    return
  end
  vim.cmd("normal! \27")
  local target = dir > 0 and (end_line + step) or (start_line - step - 1)
  vim.cmd(string.format("silent keepjumps %d,%dmove %d", start_line, end_line, target))
  v_pos[2] = v_pos[2] + dir * step
  c_pos[2] = c_pos[2] + dir * step
  vim.fn.setpos(".", v_pos)
  vim.cmd("normal! " .. mode)
  vim.fn.setpos(".", c_pos)
end

map({ "n", "x" }, "<A-j>", function()
  move_lines(1)
end, { silent = true, desc = "Move lines down" })

map({ "n", "x" }, "<A-k>", function()
  move_lines(-1)
end, { silent = true, desc = "Move lines up" })

map("n", "[d", function()
  vim.diagnostic.jump({ count = -1, float = true })
end, { desc = "Previous diagnostic" })

map("n", "]d", function()
  vim.diagnostic.jump({ count = 1, float = true })
end, { desc = "Next diagnostic" })

map("n", "[e", function()
  vim.diagnostic.jump({ count = -1, severity = vim.diagnostic.severity.ERROR, float = true })
end, { desc = "Previous error" })

map("n", "]e", function()
  vim.diagnostic.jump({ count = 1, severity = vim.diagnostic.severity.ERROR, float = true })
end, { desc = "Next error" })

-- LSP mappings are created only for buffers with an attached LSP client.
local group = vim.api.nvim_create_augroup("UserLspKeymaps", { clear = true })

vim.api.nvim_create_autocmd("LspAttach", {
  group = group,
  callback = function(args)
    local function lsp_map(lhs, rhs, desc)
      map("n", lhs, rhs, {
        buffer = args.buf,
        silent = true,
        desc = desc,
      })
    end

    lsp_map("gd", vim.lsp.buf.definition, "Go to definition")
    lsp_map("K", vim.lsp.buf.hover, "Hover documentation")
    lsp_map("<leader>rn", vim.lsp.buf.rename, "Rename symbol")
    lsp_map("<leader>ca", vim.lsp.buf.code_action, "Code action")
    lsp_map("<leader>cf", vim.lsp.buf.format, "Format buffer")
    lsp_map("<leader>d", vim.diagnostic.open_float, "Show line diagnostics")

    local client = args.data and args.data.client_id and vim.lsp.get_client_by_id(args.data.client_id)
    if not client then
      return
    end
    if client:supports_method("textDocument/rename", args.buf) then
      lsp_map("<F2>", vim.lsp.buf.rename, "Rename symbol (F2)")
    end
    if client:supports_method("textDocument/references", args.buf) then
      lsp_map("grr", function()
        require("snacks").picker.lsp_references()
      end, "References")
    end
    if client:supports_method("textDocument/implementation", args.buf) then
      lsp_map("gri", function()
        require("snacks").picker.lsp_implementations()
      end, "Implementations")
    end
    if client:supports_method("textDocument/typeDefinition", args.buf) then
      lsp_map("grt", function()
        require("snacks").picker.lsp_type_definitions()
      end, "Type definitions")
    end
    if client:supports_method("textDocument/inlayHint", args.buf) then
      lsp_map("<leader>uh", function()
        local enabled = vim.lsp.inlay_hint.is_enabled({ bufnr = args.buf })
        vim.lsp.inlay_hint.enable(not enabled, { bufnr = args.buf })
      end, "Toggle inlay hints")
    end
    if client:supports_method("textDocument/documentHighlight", args.buf) then
      lsp_map("]r", function()
        require("snacks").words.jump(vim.v.count1)
      end, "Next reference")
      lsp_map("[r", function()
        require("snacks").words.jump(-vim.v.count1)
      end, "Previous reference")
    end
  end,
})
