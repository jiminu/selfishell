local languages = require("config.languages")
local plugin = require("config.plugin_versions").spec

return {
  -- Mason UI can also be opened before any source file is read.
  plugin("mason-org/mason.nvim", {
    cmd = {
      "Mason",
      "MasonInstall",
      "MasonUninstall",
      "MasonUpdate",
      "MasonLog",
    },
    opts = {},
  }),

  plugin("mason-org/mason-lspconfig.nvim", {
    -- VeryLazy, not `ft`: an :LspInstall server outside the default filetypes
    -- still needs setup() on a fresh process, and vim.lsp.enable() re-fires
    -- FileType for buffers opened before it loads.
    event = "VeryLazy",
    cmd = {
      "LspInstall",
      "LspUninstall",
      "LspSetup",
    },
    keys = {
      { "<leader>li", "<cmd>LspSetup<CR>", desc = "Install LSP for filetype" },
    },
    dependencies = {
      plugin("mason-org/mason.nvim"),
      plugin("neovim/nvim-lspconfig"),
      plugin("saghen/blink.cmp"),
    },
    config = function()
      vim.lsp.config("*", {
        capabilities = require("blink.cmp").get_lsp_capabilities(),
      })

      -- Neovim can detect .tf files as `tf`; preserve nvim-lspconfig's
      -- defaults and append `tf` when absent.
      local ok_tf, terraform_cfg = pcall(function()
        return vim.lsp.config.terraformls
      end)
      local terraform_fts = vim.deepcopy(
        (ok_tf and type(terraform_cfg) == "table" and terraform_cfg.filetypes)
          or { "terraform", "terraform-vars" }
      )
      if not vim.list_contains(terraform_fts, "tf") then
        table.insert(terraform_fts, "tf")
      end
      vim.lsp.config("terraformls", {
        filetypes = terraform_fts,
      })

      local ok_mason, mason_err = pcall(function()
        require("mason-lspconfig").setup({
          ensure_installed = languages.lsp,
          automatic_enable = true,
        })
      end)

      require("config.lsp").setup()

      if not ok_mason then
        error(mason_err, 0)
      end
    end,
  }),
}
