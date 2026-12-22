local plugin = require("config.plugin_versions").spec

local excluded_scope_filetypes = {
  NvimTree = true,
  -- Without Tree-sitter, scope scans by indent: ~0.5 s per million lines.
  bigfile = true,
  help = true,
  lazy = true,
  log = true,
  markdown = true,
  mason = true,
  text = true,
}

local function scope_buffer_enabled(buf)
  return vim.bo[buf].buftype == "" and not excluded_scope_filetypes[vim.bo[buf].filetype]
end

local function lualine_mode_color()
  local dark = vim.o.background == "dark"
  local colors = dark and {
    background = "#262626",
    normal = "#0A7ACA",
    insert = "#4EC9B0",
    visual = "#FFAF00",
    replace = "#F44747",
    command = "#DDB6F2",
  } or {
    background = "#F5F5F5",
    normal = "#AF00DB",
    insert = "#008000",
    visual = "#9C6500",
    replace = "#FF0000",
    command = "#C2185B",
  }
  local modes = {
    i = "insert",
    R = "replace",
    s = "visual",
    t = "insert",
    v = "visual",
    V = "visual",
    ["\22"] = "visual",
    c = "command",
  }
  return {
    fg = colors[modes[vim.fn.mode(1):sub(1, 1)] or "normal"],
    bg = colors.background,
    gui = "bold",
  }
end

-- bufferline calls this again on every ColorScheme, which also fires when
-- Neovim detects the terminal background.
local function bufferline_highlights()
  local c = vim.o.background == "dark" and {
    inactive = "#858585",
    selected = "#FFFFFF",
    close_selected = "#D4D4D4",
    modified = "#D7BA7D",
  } or {
    inactive = "#616161",
    selected = "#333333",
    close_selected = "#616161",
    modified = "#895503",
  }
  return {
    fill = {
      fg = { attribute = "fg", highlight = "TabLineFill" },
      bg = { attribute = "bg", highlight = "TabLineFill" },
    },
    background = {
      fg = c.inactive,
      bg = { attribute = "bg", highlight = "TabLine" },
      italic = false,
    },
    buffer_visible = {
      fg = c.inactive,
      bg = { attribute = "bg", highlight = "TabLine" },
      italic = false,
    },
    buffer_selected = {
      fg = c.selected,
      bg = { attribute = "bg", highlight = "TabLineSel" },
      bold = false,
      italic = false,
      underline = true,
      sp = "#007ACC",
    },
    close_button = {
      fg = c.inactive,
      bg = { attribute = "bg", highlight = "TabLine" },
    },
    close_button_visible = {
      fg = c.inactive,
      bg = { attribute = "bg", highlight = "TabLine" },
    },
    close_button_selected = {
      fg = c.close_selected,
      bg = { attribute = "bg", highlight = "TabLineSel" },
      underline = true,
      sp = "#007ACC",
    },
    duplicate = {
      fg = c.inactive,
      bg = { attribute = "bg", highlight = "TabLine" },
      italic = true,
    },
    duplicate_visible = {
      fg = c.inactive,
      bg = { attribute = "bg", highlight = "TabLine" },
      italic = true,
    },
    duplicate_selected = {
      fg = c.inactive,
      bg = { attribute = "bg", highlight = "TabLineSel" },
      italic = true,
      underline = true,
      sp = "#007ACC",
    },
    modified = {
      fg = c.modified,
      bg = { attribute = "bg", highlight = "TabLine" },
    },
    modified_visible = {
      fg = c.modified,
      bg = { attribute = "bg", highlight = "TabLine" },
    },
    modified_selected = {
      fg = c.modified,
      bg = { attribute = "bg", highlight = "TabLineSel" },
      underline = true,
      sp = "#007ACC",
    },
    separator = {
      fg = { attribute = "bg", highlight = "TabLineFill" },
      bg = { attribute = "bg", highlight = "TabLine" },
    },
    separator_visible = {
      fg = { attribute = "bg", highlight = "TabLineFill" },
      bg = { attribute = "bg", highlight = "TabLine" },
    },
    separator_selected = {
      fg = { attribute = "bg", highlight = "TabLineFill" },
      bg = { attribute = "bg", highlight = "TabLineSel" },
      underline = true,
      sp = "#007ACC",
    },
    indicator_selected = {
      fg = "#007ACC",
      bg = { attribute = "bg", highlight = "TabLineSel" },
      underline = true,
      sp = "#007ACC",
    },
  }
end

return {
  plugin("mofiqul/vscode.nvim", {
    lazy = false,
    priority = 1000,
    opts = {
      group_overrides = {
        ScrollbarMinimapViewport = { link = "StatusLine" },
        -- Restore VS Code Dark+/Light+ variable color (`vscLightBlue`) after
        -- mofiqul/vscode.nvim#253 changed `@variable` to plain foreground.
        ["@variable"] = { link = "@variable.parameter" },
      },
    },
    config = function(_, opts)
      require("vscode").setup(opts)
      vim.cmd.colorscheme("vscode")
    end,
  }),

  plugin("nvim-tree/nvim-tree.lua", {
    main = "nvim-tree",
    config = function(_, opts)
      local remote = require("config.git_remote")
      opts.renderer.decorators = {
        "Git", "Open", "Hidden", "Modified", "Bookmark", "Diagnostics", "Copied", "Cut", remote.decorator(),
      }
      require("nvim-tree").setup(opts)
      -- nvim-tree records diagnostics only on DiagnosticChanged; replay those
      -- reported before this lazy load.
      for _, buf in ipairs(vim.api.nvim_list_bufs()) do
        local diagnostics = vim.diagnostic.get(buf)
        if #diagnostics > 0 then
          vim.api.nvim_exec_autocmds("DiagnosticChanged", {
            group = "NvimTree",
            buf = buf,
            data = { diagnostics = diagnostics },
          })
        end
      end
      local api = require("nvim-tree.api")
      for _, event in ipairs({ api.events.Event.TreePreOpen, api.events.Event.TreeClose }) do
        api.events.subscribe(event, function() require("config.dap").preserve_ui_sizes() end)
      end
      remote.setup()
    end,
    cmd = {
      "NvimTreeToggle",
      "NvimTreeOpen",
      "NvimTreeFindFile",
      "NvimTreeFocus",
    },
    keys = {
      {
        "<leader>e",
        "<cmd>NvimTreeToggle<CR>",
        desc = "Toggle file explorer",
      },
      {
        "<leader>E",
        "<cmd>NvimTreeFindFile!<CR>",
        desc = "Reveal current file",
      },
    },
    opts = {
      on_attach = function(bufnr)
        require("nvim-tree.api").config.mappings.default_on_attach(bufnr)
        -- nvim-tree's Info popup; the window navigation in config.keymaps wins.
        vim.keymap.del("n", "<C-k>", { buffer = bufnr })
      end,
      view = {
        -- Scale with the terminal width instead of nvim-tree's default
        -- content-based adaptive sizing, which ignores terminal size.
        width = function()
          local computed = math.floor(vim.o.columns * 0.25)
          return math.max(20, math.min(30, computed))
        end,
      },
      -- nvim-tree hides gitignored entries entirely by default; show them
      -- so they can be dimmed by the git decorator below instead.
      filters = {
        git_ignored = false,
      },
      diagnostics = {
        enable = true,
        show_on_dirs = true,
        severity = { min = vim.diagnostic.severity.WARN },
      },
      renderer = {
        add_trailing = true,
        group_empty = true,
        highlight_git = "name",
        -- The default undercurl leaves the Git name color visible.
        highlight_diagnostics = "name",
        indent_markers = {
          enable = true,
          inline_arrows = true,
          icons = {
            edge = " ",
          },
        },
        icons = {
          git_placement = "right_align",
          glyphs = {
            folder = {
              arrow_closed = ">",
              arrow_open = "v",
            },
            git = {
              unstaged = "M",
              staged = "S",
              unmerged = "!",
              renamed = "R",
              untracked = "U",
              deleted = "D",
              ignored = "",
            },
          },
          show = {
            file = false,
            folder = false,
            folder_arrow = true,
            git = true,
            diagnostics = false,
          },
        },
      },
    },
  }),

  plugin("akinsho/bufferline.nvim", {
    event = "VeryLazy",
    keys = {
      {
        "[b",
        "<cmd>BufferLineCyclePrev<CR>",
        desc = "Previous buffer",
      },
      {
        "]b",
        "<cmd>BufferLineCycleNext<CR>",
        desc = "Next buffer",
      },
    },
    opts = {
      options = {
        always_show_bufferline = false,
        -- Disable icon lookups to avoid loading nvim-web-devicons.
        show_buffer_icons = false,
        close_command = function(bufnr)
          Snacks.bufdelete(bufnr)
        end,
        right_mouse_command = function(bufnr)
          Snacks.bufdelete(bufnr)
        end,
        indicator = {
          style = "underline",
        },
        show_close_icon = false,
        max_name_length = 24,
        tab_size = 16,
        offsets = {
          {
            filetype = "NvimTree",
            text = "EXPLORER",
            text_align = "left",
            highlight = "TabLineFill",
            separator = true,
          },
        },
      },
      highlights = bufferline_highlights,
    },
  }),

  plugin("nvim-lualine/lualine.nvim", {
    event = "VeryLazy",
    config = function(_, opts)
      require("config.git_remote").setup()
      require("lualine").setup(opts)
    end,
    opts = {
      options = {
        theme = "vscode",
        globalstatus = true,
        component_separators = "",
        section_separators = "",
      },
      sections = {
        lualine_a = {
          {
            "mode",
            color = lualine_mode_color,
          },
        },
        lualine_b = {},
        lualine_c = {
          {
            "branch",
            color = function()
              return { fg = string.format("#%06x", vim.api.nvim_get_hl(0, { name = "SelfishellGitAdded", link = false }).fg) }
            end,
            padding = { left = 0, right = 1 },
          },
          {
            function() return require("config.git_remote").status():match("↑%d+") or "" end,
            color = function()
              return { fg = string.format("#%06x", vim.api.nvim_get_hl(0, { name = "SelfishellGitAdded", link = false }).fg) }
            end,
            padding = 0,
          },
          {
            function() return require("config.git_remote").status():match("↓%d+") or "" end,
            color = function()
              return { fg = string.format("#%06x", vim.api.nvim_get_hl(0, { name = "SelfishellGitDeleted", link = false }).fg) }
            end,
            padding = 0,
          },
          {
            "filename",
            path = 1,
            -- lualine's path shortening slices segments by byte and corrupts UTF-8.
            shorting_target = 0,
            symbols = {
              modified = " ●",
              readonly = " 󰌾",
              unnamed = "[No Name]",
              newfile = "[New]",
            },
          },
          {
            "diagnostics",
            sources = { "nvim_diagnostic" },
            sections = { "error", "warn" },
          },
        },
        lualine_x = {
          {
            "filetype",
            icons_enabled = false,
          },
          "location",
          "progress",
        },
        lualine_y = {},
        lualine_z = {},
      },
      inactive_sections = {
        lualine_a = {},
        lualine_b = {},
        lualine_c = {},
        lualine_x = {},
        lualine_y = {},
        lualine_z = {},
      },
    },
  }),

  -- Load eagerly and enable directly: Snacks' BufReadPost hook misses new and unnamed buffers.
  plugin("folke/snacks.nvim", {
    lazy = false,
    priority = 1000,
    keys = {
      {
        "<leader>ff",
        function()
          Snacks.picker.files()
        end,
        desc = "Find files",
      },
      {
        "<leader>fF",
        function()
          Snacks.picker.files({ hidden = true })
        end,
        desc = "Find all files",
      },
      {
        "<leader>fg",
        function()
          Snacks.picker.grep()
        end,
        desc = "Live grep",
      },
      {
        "<leader>fG",
        function()
          Snacks.picker.grep({ hidden = true })
        end,
        desc = "Live grep all files",
      },
      {
        "<leader>fw",
        function()
          Snacks.picker.grep_word()
        end,
        mode = { "n", "x" },
        desc = "Grep word or selection",
      },
      {
        "<leader>fb",
        function()
          Snacks.picker.buffers()
        end,
        desc = "Buffers",
      },
      {
        "<leader>fo",
        function()
          Snacks.picker.recent()
        end,
        desc = "Recent files",
      },
      {
        "<leader>fu",
        function()
          Snacks.picker.undo()
        end,
        desc = "Undo history",
      },
      {
        "<leader>fh",
        function()
          Snacks.picker.help()
        end,
        desc = "Help tags",
      },
      {
        "<leader>fk",
        function()
          Snacks.picker.keymaps()
        end,
        desc = "Keymaps",
      },
      {
        "<leader>fc",
        function()
          Snacks.picker.commands()
        end,
        desc = "Commands",
      },
      {
        "<leader>fd",
        function()
          Snacks.picker.diagnostics()
        end,
        desc = "Diagnostics",
      },
      {
        "<leader>fs",
        function()
          Snacks.picker.lsp_symbols()
        end,
        desc = "Document symbols",
      },
      {
        "<leader>fS",
        function()
          Snacks.picker.lsp_workspace_symbols()
        end,
        desc = "Workspace symbols",
      },
      {
        "<leader>fr",
        function()
          Snacks.picker.resume()
        end,
        desc = "Resume picker",
      },
      {
        "<leader>/",
        function()
          Snacks.picker.lines()
        end,
        desc = "Fuzzy search in buffer",
      },
      -- Snacks' own <leader>g prefix: these ask what changed across the
      -- repository, while gitsigns' <leader>h acts on the hunk at the cursor.
      {
        "<leader>gg",
        function()
          Snacks.lazygit()
        end,
        desc = "Open Lazygit",
      },
      {
        "<leader>gs",
        function()
          Snacks.picker.git_status()
        end,
        desc = "Git status",
      },
      {
        "<leader>gd",
        function()
          Snacks.picker.git_diff()
        end,
        desc = "Changed hunks",
      },
      {
        "<leader>gD",
        function()
          Snacks.picker.git_diff({ base = "HEAD~1" })
        end,
        desc = "Changed hunks against previous commit",
      },
      {
        "<leader>gl",
        function()
          Snacks.picker.git_log()
        end,
        desc = "Git log",
      },
      {
        "<leader>gf",
        function()
          Snacks.picker.git_log_file()
        end,
        desc = "Git log for current file",
      },
      {
        "<leader>tt",
        function()
          local dap = require("config.dap")
          dap.preserve_ui_sizes()
          Snacks.terminal.toggle(nil, {
            cwd = vim.fn.getcwd(),
            win = {
              position = "bottom",
              height = 0.3,
              on_close = function()
                dap.preserve_ui_sizes()
              end,
            },
          })
        end,
        desc = "Toggle terminal",
      },
    },
    opts = {
      -- Files over 1.5 MB or minified open as `bigfile`, skipping LSP and
      -- Tree-sitter. The statusline filetype says so; the notice would prompt.
      bigfile = {
        notify = false,
      },
      -- Keep automatic symbol highlights out of Insert mode and non-code buffers.
      words = {
        enabled = true,
        modes = { "n" },
        filter = function(buf)
          return vim.g.snacks_words ~= false
            and vim.b[buf].snacks_words ~= false
            and vim.bo[buf].buftype == ""
            and vim.bo[buf].filetype ~= "bigfile"
        end,
      },
      -- Selfishell installs ripgrep, but not fd.
      picker = {
        ui_select = false,
        sources = {
          files = {
            cmd = "rg",
            icons = { files = { enabled = false } },
          },
          grep = {
            icons = { files = { enabled = false } },
          },
          grep_word = {
            icons = { files = { enabled = false } },
          },
          buffers = {
            icons = { files = { enabled = false } },
          },
          recent = {
            icons = { files = { enabled = false } },
          },
          -- Include diagnostics across the whole workspace.
          diagnostics = {
            filter = { cwd = false },
          },
          lsp_references = {
            icons = { files = { enabled = false } },
          },
          lsp_implementations = {
            icons = { files = { enabled = false } },
          },
          lsp_type_definitions = {
            icons = { files = { enabled = false } },
          },
          git_status = {
            icons = { files = { enabled = false } },
          },
          git_diff = {
            icons = { files = { enabled = false } },
          },
        },
      },
      indent = {
        enabled = true,
        indent = {
          enabled = false,
        },
        animate = {
          enabled = false,
        },
        scope = {
          enabled = true,
          char = "│",
          underline = false,
          hl = "SnacksIndentScope",
          treesitter = {
            enabled = true,
            -- Disables Snacks' built-in block-node whitelist so scope isn't
            -- limited to a fixed set of Tree-sitter node types per language.
            blocks = { enabled = false },
          },
          filter = scope_buffer_enabled,
        },
        chunk = {
          enabled = false,
        },
        filter = scope_buffer_enabled,
      },
    },
    config = function(_, opts)
      require("snacks").setup(opts)
      Snacks.indent.enable()
      -- Snacks skips the size check when the detected path differs from the
      -- symlink-resolved buffer name (macOS /tmp too); rerun with the resolved
      -- path. `.*` would replace Snacks' rule. Drop after folke/snacks.nvim#2973.
      vim.filetype.add({
        pattern = {
          [".+"] = function(path, buf)
            local name = buf and vim.api.nvim_buf_get_name(buf)
            if not path or not name or path == name or vim.fn.resolve(path) ~= name then
              return
            end
            if vim.filetype.match({ filename = name, buf = buf }) == "bigfile" then
              return "bigfile"
            end
          end,
        },
      })
    end,
  }),

  plugin("lewis6991/gitsigns.nvim", {
    event = { "BufReadPre", "BufNewFile" },
    opts = {
      current_line_blame_opts = {
        delay = 500,
        ignore_whitespace = true,
      },
      preview_config = {
        border = "rounded",
      },
      on_attach = function(bufnr)
        local gitsigns = require("gitsigns")

        local function map(mode, lhs, rhs, desc)
          vim.keymap.set(mode, lhs, rhs, {
            buffer = bufnr,
            silent = true,
            desc = desc,
          })
        end

        -- Navigate Git changes while preserving Vim's diff-mode mappings.
        map("n", "]c", function()
          if vim.wo.diff then
            vim.cmd.normal({ "]c", bang = true })
          else
            gitsigns.nav_hunk("next")
          end
        end, "Next Git change")

        map("n", "[c", function()
          if vim.wo.diff then
            vim.cmd.normal({ "[c", bang = true })
          else
            gitsigns.nav_hunk("prev")
          end
        end, "Previous Git change")

        map("n", "<leader>hp", gitsigns.preview_hunk, "Preview Git hunk")
        map("n", "<leader>hi", gitsigns.preview_hunk_inline, "Preview Git hunk inline")
        map("n", "<leader>hs", gitsigns.stage_hunk, "Stage Git hunk")
        map("n", "<leader>hr", gitsigns.reset_hunk, "Reset Git hunk")

        map("x", "<leader>hs", function()
          gitsigns.stage_hunk({
            vim.fn.line("."),
            vim.fn.line("v"),
          })
        end, "Stage selected Git lines")

        map("x", "<leader>hr", function()
          gitsigns.reset_hunk({
            vim.fn.line("."),
            vim.fn.line("v"),
          })
        end, "Reset selected Git lines")

        map("n", "<leader>hb", function()
          gitsigns.blame_line({ full = true })
        end, "Show Git blame")

        map("n", "<leader>hd", gitsigns.diffthis, "Diff against Git index")

        map("n", "<leader>hD", function()
          gitsigns.diffthis("~")
        end, "Diff against previous commit")

        map("n", "<leader>ub", gitsigns.toggle_current_line_blame, "Toggle Git blame")
        map("n", "<leader>uW", gitsigns.toggle_word_diff, "Toggle Git word diff")

        map({ "o", "x" }, "ih", gitsigns.select_hunk, "Select Git hunk")
      end,
    },
  }),

  plugin("petertriho/nvim-scrollbar", {
    main = "scrollbar",
    event = { "BufReadPost", "BufNewFile" },
    keys = {
      {
        "<leader>uM",
        function()
          vim.cmd("MinimapToggle")
          local tables = package.loaded["config.markdown_table"]
          if tables then tables.refresh() end
        end,
        desc = "Toggle minimap",
      },
    },
    opts = {
      minimap = {
        enabled = true,
        preset = "vscode",
        -- Keep the minimap hidden under the cursor at the scrollbar column too.
        placement = { stack = "below" },
      },
      scrollbar = {
        visibility = "active",
        hide_if_all_visible = true,
        events = {
          -- Temporary workaround for petertriho/nvim-scrollbar#140. The fix is on main
          -- (be44693, PR #141), still untagged after v2.0.0. When pinning the next
          -- release, remove this list and the statusline block in scrollbar_smoke.lua.
          OptionSet = { pattern = {
            "ambiwidth", "breakindent", "cmdheight", "concealcursor", "conceallevel", "diff", "display",
            "foldcolumn", "foldenable", "foldexpr", "foldignore", "foldlevel", "foldmarker", "foldmethod",
            "foldminlines", "foldnestmax", "laststatus", "linebreak", "list", "listchars", "number",
            "numberwidth", "relativenumber", "showbreak", "showtabline", "signcolumn", "smoothscroll",
            "statuscolumn", "tabstop", "winbar", "wrap", "wrapcolumn",
          } },
        },
        layout = { columns = { { "thumb", "marks" } } },
        mouse = false,
        overlap = { reserve = false, show_through = 60 },
        thumb = {
          highlight = { bg = "#797979" },
        },
      },
      marks = {
        Error = { text = { "•", "•" } },
        GitAdd = { text = "│" },
        GitChange = { text = "│" },
      },
      -- Plugin windows use scratch buffers; blink.cmp names its windows only
      -- after opening them, too late for a filetype match on the first open.
      exclude = {
        buftypes = { "terminal", "nofile" },
        filetypes = { "prompt", "help" },
      },
      providers = {
        -- Keep cursor marks disabled to avoid redraws on every cursor move.
        cursor = false,
        diagnostic = true,
        gitsigns = true,
        marks = false,
        search = false,
      },
    },
  }),

  plugin("OXY2DEV/markview.nvim", {
    ft = { "markdown", "quarto", "rmd", "typst", "asciidoc" },
    keys = {
      {
        "<leader>um",
        "<cmd>Markview toggle<CR>",
        desc = "Toggle document preview",
      },
    },
    opts = function()
      return {
        preview = { icon_provider = "internal" },
        renderers = require("config.markdown_table").setup(),
      }
    end,
  }),
}
