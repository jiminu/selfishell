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
    },
    keys = {
      {
        "<leader>li",
        function()
          -- Mason lists Terraform servers under `terraform` and has no `tf` entry.
          vim.cmd(vim.bo.filetype == "tf" and "LspInstall terraform" or "LspInstall")
        end,
        desc = "Install LSP for filetype",
      },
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

      -- Extend terraformls to cover .tf files that Neovim detects as `tf`.
      local terraform = vim.lsp.config.terraformls
      if terraform and terraform.filetypes and not vim.list_contains(terraform.filetypes, "tf") then
        local filetypes = vim.deepcopy(terraform.filetypes)
        table.insert(filetypes, "tf")
        vim.lsp.config("terraformls", { filetypes = filetypes })
      end

      require("mason-lspconfig").setup({
        ensure_installed = languages.lsp,
        automatic_enable = true,
      })
    end,
  }),
}
