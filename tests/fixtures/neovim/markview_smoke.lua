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
print("Markdown table smoke: OK")
