local modules = {
  "plugins.completion",
  "plugins.dap",
  "plugins.editor",
  "plugins.lsp",
  "plugins.ui",
}

local specs = {}

for _, module in ipairs(modules) do
  specs[module] = require(module)
  assert(type(specs[module]) == "table", "Invalid plugin spec: " .. module)
end

local treesitter = vim.tbl_filter(function(spec)
  return spec[1] == "nvim-treesitter/nvim-treesitter"
end, specs["plugins.editor"])[1]

assert(treesitter, "nvim-treesitter spec was not found")
assert(not treesitter.build, "A lazy.nvim build hook can race with Selfishell's Tree-sitter parser update")

local snacks = vim.tbl_filter(function(spec)
  return spec[1] == "folke/snacks.nvim"
end, specs["plugins.ui"])[1]

assert(snacks, "folke/snacks.nvim spec was not found")
assert(snacks.lazy == false, "Snacks must load eagerly so it can attach to the first buffer's BufReadPost")
assert(type(snacks.config) == "function",
  "Snacks must explicitly enable indent after setup, since Snacks never binds it to BufNewFile")

local indent = snacks.opts.indent

assert(type(indent.filter) == "function", "Indent rendering must filter excluded buffers")
assert(type(indent.scope.filter) == "function", "Scope detection must filter excluded buffers")

local excluded = { NvimTree = true, help = true, markdown = true }
for filetype in pairs(excluded) do
  vim.bo.filetype = filetype
  assert(indent.filter(0) == false, "Indent rendering did not exclude filetype: " .. filetype)
  assert(indent.scope.filter(0) == false, "Scope detection did not exclude filetype: " .. filetype)
end
vim.bo.filetype = "lua"
assert(indent.filter(0) == true, "Indent rendering incorrectly excluded an ordinary buffer")
assert(indent.scope.filter(0) == true, "Scope detection incorrectly excluded an ordinary buffer")

-- A configuration-only update can leave Neovim 0.12 without CmdAtom.
local exists = vim.fn.exists
vim.fn.exists = function(name) return name == "##CmdAtom" and 0 or exists(name) end
local renderers = require("config.markdown_table").setup()
vim.fn.exists = exists
assert(not renderers, "Keep Markview's default renderer without CmdAtom")

print("pinned plugin specs: OK")
