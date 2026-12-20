local languages = require("config.languages")
local target

for _, spec in ipairs(require("plugins.lsp")) do
  if spec[1] == "mason-org/mason-lspconfig.nvim" then
    target = spec
  end
end

assert(target, "mason-lspconfig spec is missing")

-- Not filetype-gated: an :LspInstall server outside the defaults still needs
-- setup() on a fresh process. VeryLazy keeps the registry work off the first screen.
assert(target.ft == nil, "mason-lspconfig plugin loading must not be limited to default LSP filetypes")
assert(target.event == "VeryLazy", "mason-lspconfig must load on VeryLazy: " .. vim.inspect(target.event))

package.preload["blink.cmp"] = function()
  return {
    get_lsp_capabilities = function()
      return {}
    end,
  }
end

local setup_opts
package.preload["mason-lspconfig"] = function()
  return {
    setup = function(opts)
      setup_opts = opts
    end,
  }
end

vim.lsp.config("terraformls", { filetypes = { "terraform", "terraform-vars", "hcl" } })
target.config()

package.preload["blink.cmp"] = nil
package.preload["mason-lspconfig"] = nil

assert(setup_opts, "mason-lspconfig.setup() was not called")
assert(
  vim.deep_equal(setup_opts.ensure_installed, languages.lsp),
  "mason-lspconfig must install Selfishell's default LSP servers: " .. vim.inspect(setup_opts.ensure_installed)
)
for _, server in ipairs(setup_opts.ensure_installed) do
  assert(server:match("^[%w_]+@v?%d[%d%.%-]*$"), "default LSP must pin an exact version: " .. server)
end

assert(setup_opts.automatic_enable, "Mason must enable installed servers")
assert(vim.deep_equal(vim.lsp.config.terraformls.filetypes, { "terraform", "terraform-vars", "hcl", "tf" }),
  "terraformls must support tf and preserve configured filetypes")

local install_args
vim.api.nvim_create_user_command("LspInstall", function(opts)
  install_args = opts.args
end, { nargs = "*" })
vim.g.mapleader = " "
for _, key in ipairs(target.keys) do
  if key[1] == "<leader>li" then
    vim.keymap.set("n", key[1], key[2])
  end
end
for ft, expected in pairs({ go = "", tf = "terraform", ["terraform-vars"] = "" }) do
  vim.bo.filetype = ft
  install_args = nil
  vim.api.nvim_feedkeys(" li", "mx", false)
  assert(install_args == expected, "unexpected :LspInstall arguments for " .. ft .. ": " .. tostring(install_args))
end

print("LSP Mason setup: OK")
