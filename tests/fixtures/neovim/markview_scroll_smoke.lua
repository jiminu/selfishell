-- A wrapped row has only one cursor position. The rest, including the
-- bottom border at EOF, must remain reachable with normal motions.
local api = vim.api
local buf = api.nvim_get_current_buf()
local markview = require("markview")
local ns = require("markview.renderers.markdown").ns
vim.o.laststatus, vim.o.lines, vim.o.columns = 0, 23, 66
vim.wo.wrap = true
markview.render(buf, { enable = true, hybrid_mode = false })
local height = api.nvim_win_get_height(0)
assert(height == 22, "expected a 22-line window, got " .. height)

local function move(key)
  vim.cmd("normal! " .. key)
  -- Headless startup commands run before the main CursorMoved event loop.
  local line = vim.fn.line(".")
  api.nvim_exec_autocmds("CursorMoved", { buffer = buf })
  vim.cmd("redraw!")
  assert(vim.fn.line(".") == line, "table scrolling moved the cursor")
end

local function screen()
  local chars = {}
  for row = 1, height do
    for col = 1, vim.o.columns do chars[#chars + 1] = vim.fn.screenstring(row, col) end
  end
  return table.concat(chars)
end

-- With wrap already enabled, the first page motion can precede any
-- CursorMoved or OptionSet event. Row two straddles the page boundary.
vim.cmd("redraw!")
local first_page = screen()
assert(first_page:find("T02X02") and not first_page:find("T02X03"), "unexpected first page")
move(vim.keycode("<C-f>"))
assert(screen():find("T02X03"), "first page-down skipped the start of row two")

vim.o.lines = 21
height = api.nvim_win_get_height(0)
assert(height == 20, "expected a 20-line window, got " .. height)
local function check_motion(key, backwards)
  move("gg0zt")
  if backwards then
    move("G")
    local last = screen()
    assert(last:find("T08X14") and last:find("╰"), "G hid the end of the last row")
  end
  local seen = {}
  for _ = 1, 16 do
    local visible = screen()
    for word in visible:gmatch("T%d%dX%d%d") do seen[word] = true end
    if visible:find(backwards and "╭" or "╰") then break end
    move(key)
  end
  assert(vim.tbl_count(seen) == 8 * 14, vim.fn.keytrans(key) .. " saw " .. vim.tbl_count(seen) .. "/112 lines")
end
check_motion("gj")
check_motion("gk", true)
check_motion(vim.keycode("<C-f>"))
check_motion(vim.keycode("<C-b>"), true)

-- A previous jump can leave the context mark on the current line. Paging
-- to EOF must still show the middle row before revealing the last one.
move("10G0ztm'")
assert(screen():find("T07X01"), "expected the start of row seven")
move(vim.keycode("<C-f>"))
assert(screen():find("T07X02"), "page-down skipped the rest of row seven")

-- Repositioning the viewport changes page overlap without moving the cursor.
for _, key in ipairs({ "zt", "zz" }) do
  move("gg0zt")
  move(vim.keycode("<C-f>"))
  move(vim.keycode("<C-f>"))
  vim.cmd("normal! " .. key)
  vim.cmd("redraw!")
  api.nvim_exec_autocmds("WinScrolled", { pattern = tostring(api.nvim_get_current_win()) })
  move("gj")
  assert(screen():find("T05X14"), key .. " left the next row partially hidden")
end

-- Reflow at EOF does not move the cursor or trigger CursorMoved.
local function at_end()
  vim.cmd("redraw!")
  local visible = screen()
  return vim.fn.line(".") == 12 and visible:find("T08X14") and visible:find("╰")
end
vim.o.columns = 125
vim.wo.wrap = false
markview.render(buf, { enable = true, hybrid_mode = false })
move("gg0zt")
move("G0")
vim.wo.wrap = true
markview.render(buf, { enable = true, hybrid_mode = false })
api.nvim_exec_autocmds("OptionSet", { pattern = "wrap" })
assert(vim.wait(1000, at_end), "enabling wrap at EOF hid the last row")
vim.o.columns = 66
api.nvim_exec_autocmds("WinResized", { pattern = tostring(api.nvim_get_current_win()) })
assert(vim.wait(1000, function()
  local marks = api.nvim_buf_get_extmarks(buf, ns, { 11, 0 }, { 11, -1 }, { type = "virt_lines", details = true })
  return #marks == 1 and #marks[1][4].virt_lines == 14 and at_end()
end), "narrowing the window at EOF hid the last row")

-- The 14 lines of text fit, but the divider fills the 15th line.
vim.o.lines = 16
markview.render(buf, { enable = true, hybrid_mode = false })
local extra = api.nvim_buf_get_extmarks(buf, ns, { 4, 0 }, { 4, -1 }, { type = "virt_lines" })
assert(#extra == 0, "expected native rendering for a window-sized row")
assert(not vim.bo.modified, "scrolling changed the Markdown source")
print("Markdown scrolling smoke: OK")
