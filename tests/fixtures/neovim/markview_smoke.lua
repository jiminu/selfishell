-- A horizontally scrolled table used to print its column on every render.
vim.o.columns = 80
vim.cmd("normal! 3G$")
vim.cmd.redraw()
local left = vim.fn.winsaveview().leftcol
assert(left > 0, "expected a horizontally scrolled table")
local buf = vim.api.nvim_get_current_buf()
local markview = require("markview")
vim.cmd("messages clear")
markview.render(buf, { enable = true, hybrid_mode = false })
for line in vim.fn.execute("messages"):gmatch("[^\n]+") do
  assert(line ~= tostring(left), "Markview printed the horizontal scroll offset")
end

-- Wrapping must preserve both cell boundaries and the source text.
local original = vim.api.nvim_buf_get_lines(buf, 0, -1, false)
vim.cmd("normal! gg0")
local function toggle_wrap()
  vim.api.nvim_feedkeys(vim.keycode("<Space>uw"), "xt", false)
end
toggle_wrap()
assert(vim.wo.wrap, "wrap shortcut failed")
markview.render(buf, { enable = true, hybrid_mode = false })
vim.cmd("redraw!")
local first = vim.fn.screenpos(0, 3, 1).row
local last = vim.fn.screenpos(0, 4, 1).row
local bottom = vim.fn.screenpos(0, 5, 1).row - 1
assert(first > 0 and last > first + 2 and bottom > last + 1, "wide Markdown cells did not wrap")
local expected, text = nil, {}
local divider = { "├", "┼", "┤" }
for row = first, bottom - 1 do
  local borders = {}
  for col = 1, vim.o.columns do
    local char = vim.fn.screenstring(row, col)
    local edge = row == last - 1 and divider[#borders + 1] or "│"
    if char == edge then borders[#borders + 1] = col end
    text[#text + 1] = char
  end
  expected = expected or borders
  assert(#borders == 3 and vim.deep_equal(borders, expected), "misaligned table at screen row " .. row)
end
local rendered = table.concat(text)
local _, letters = rendered:gsub("x", "")
local _, words = rendered:gsub("답변", "")
assert(letters == 210 and words == 10 and rendered:find("한글") and rendered:find("code") and rendered:find("link"),
  "wrapped preview lost cell text")
-- Inline decorations underneath the overlay can wrap onto an extra screen line.
local inline = require("markview.renderers.markdown_inline")
assert(#vim.api.nvim_buf_get_extmarks(buf, inline.ns, { 2, 0 }, { 2, -1 }, {}) == 0,
  "inline decorations leaked into the wrapped table")

-- Only the final size in a burst needs a new table layout.
local actions = require("markview.actions")
local render, renders = actions.render, 0
actions.render = function(target, ...)
  if target == buf then renders = renders + 1 end
  return render(target, ...)
end
local function resize()
  vim.api.nvim_exec_autocmds("WinResized", { pattern = tostring(vim.api.nvim_get_current_win()) })
end
for _ = 1, 10 do resize() end
assert(renders == 0, "resize rendered before the burst ended")
assert(vim.wait(1000, function() return renders > 0 end) and renders == 1, "expected a single resized preview")

resize()
toggle_wrap()
local before = renders
vim.wait(150)
assert(renders == before, "delayed resize rendered after nowrap")
actions.render = render
markview.render(buf, { enable = true, hybrid_mode = false })
vim.cmd("redraw!")
assert(not vim.wo.wrap and vim.fn.screenpos(0, 4, 1).row == first + 1, "nowrap kept extra rows")
assert(#vim.api.nvim_buf_get_extmarks(buf, inline.ns, { 2, 0 }, { 2, -1 }, {}) > 0,
  "nowrap did not restore Markview inline decorations")

-- Reusing an existing split does not trigger WinResized. Both views must
-- follow the narrowest width until the narrow view switches buffers.
local ns = require("markview.renderers.markdown").ns
local function preview_width()
  for _, mark in ipairs(vim.api.nvim_buf_get_extmarks(buf, ns, { 0, 0 }, { 0, -1 }, { details = true })) do
    if mark[4].virt_text_pos == "overlay" and mark[4].virt_text then
      local size = 0
      for _, chunk in ipairs(mark[4].virt_text) do size = size + vim.api.nvim_strwidth(chunk[1]) end
      return size
    end
  end
  return 0
end
vim.o.columns = 160
vim.cmd("set wrap")
vim.cmd("vnew | vertical resize 60")
assert(vim.wait(1000, function() return preview_width() > 60 end), "expected a wide first view")
vim.cmd("buffer " .. buf)
assert(vim.wo.wrap and vim.wait(1000, function()
  local size = preview_width()
  return size > 0 and size <= 60
end), "table did not shrink for a second view")
-- Force Markview's large-document path, which visits overlapping windows twice.
markview.setup({ preview = { max_buf_lines = 1 } })
markview.render(buf, { enable = true, hybrid_mode = false })
local continuation = vim.api.nvim_buf_get_extmarks(buf, ns, { 2, 0 }, { 2, -1 }, { type = "virt_lines" })
assert(#continuation == 1, "duplicate wrapped lines in overlapping views")
vim.cmd("enew")
assert(vim.wait(1000, function() return preview_width() > 60 end), "table stayed narrow after leaving a split")
assert(vim.deep_equal(original, vim.api.nvim_buf_get_lines(buf, 0, -1, false)), "table preview changed source")
print("Markdown table smoke: OK")
