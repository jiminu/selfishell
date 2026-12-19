local M = {}

-- Curated filetype -> mason-lspconfig server recommendations.
-- Default pinned servers live in config/languages.lua; everything here is
-- optional and installed on demand into Mason's user-managed area.
M.recommended = {
  -- Backend / systems
  go = "gopls",
  gomod = "gopls",
  gowork = "gopls",
  gotmpl = "gopls",
  rust = "rust_analyzer",
  c = "clangd",
  cpp = "clangd",
  objc = "clangd",
  objcpp = "clangd",
  cuda = "clangd",
  java = "jdtls",
  kotlin = "kotlin_lsp",
  cs = "omnisharp",
  ruby = "ruby_lsp",
  eruby = "ruby_lsp",
  php = "intelephense",
  zig = "zls",
  zir = "zls",
  elixir = "elixirls",
  eelixir = "elixirls",
  heex = "elixirls",

  -- Frontend / web
  typescript = "vtsls",
  typescriptreact = "vtsls",
  javascript = "vtsls",
  javascriptreact = "vtsls",
  html = "html",
  css = "cssls",
  scss = "cssls",
  less = "cssls",
  svelte = "svelte",
  graphql = "graphql",
  prisma = "prismals",

  -- Infra / DevOps / data
  terraform = "terraformls",
  ["terraform-vars"] = "terraformls",
  tf = "terraformls",
  dockerfile = "dockerls",
  ["yaml.docker-compose"] = "docker_compose_language_service",
  helm = "helm_ls",
  ["yaml.helm-values"] = "helm_ls",
  ["yaml.ansible"] = "ansiblels",
  nginx = "nginx_language_server",
  sql = "sqlls",
  mysql = "sqlls",
  proto = "buf_ls",
  cmake = "neocmake",

  -- Docs / typesetting
  tex = "texlab",
  plaintex = "texlab",
  bib = "texlab",
  typst = "tinymist",
}

-- Equivalent primary servers that satisfy a recommendation. Generic or
-- auxiliary servers (yamlls, eslint, tailwindcss, biome, tflint, ltex) are
-- excluded intentionally so they do not suppress specialized recommendations.
M.alternatives = {
  vtsls = {
    { name = "ts_ls" },
    { name = "denols", attach_only = true },
  },
  clangd = {
    { name = "ccls", filetypes = { "c", "cpp", "objc", "objcpp" } },
  },
  kotlin_lsp = {
    { name = "kotlin_language_server" },
  },
  omnisharp = {
    { name = "csharp_ls" },
    { name = "roslyn" },
  },
  ruby_lsp = {
    { name = "solargraph", filetypes = { "ruby" } },
  },
  intelephense = {
    { name = "phpactor" },
  },
  elixirls = {
    { name = "lexical" },
    { name = "nextls" },
  },
  sqlls = {
    { name = "sqls" },
    { name = "postgres_lsp", filetypes = { "sql" } },
  },
  buf_ls = {
    { name = "protols" },
  },
  neocmake = {
    { name = "cmake" },
  },
  terraformls = {
    { name = "tofu_ls", filetypes = { "terraform", "terraform-vars" } },
  },
}

local notified = {}
local registry_listener_registered = false

function M.server_for(filetype)
  return M.recommended[filetype]
end

function M._has_ui()
  return #vim.api.nvim_list_uis() > 0
end

local function buffer_ineligible_reason(buf)
  if not vim.api.nvim_buf_is_valid(buf) or not vim.api.nvim_buf_is_loaded(buf) then
    return "invalid"
  end
  if vim.bo[buf].buftype ~= "" then
    return "special"
  end
  local ft = vim.bo[buf].filetype
  if ft == "" then
    return "empty"
  end
  if ft == "bigfile" then
    return "bigfile"
  end
  return nil, ft
end

local function is_buf_visible_in_current_tab(buf)
  for _, win in ipairs(vim.api.nvim_tabpage_list_wins(0)) do
    if vim.api.nvim_win_is_valid(win) and vim.api.nvim_win_get_buf(win) == buf then
      return true
    end
  end
  return false
end

local function mason_install_state(server)
  local ok_mappings, mappings = pcall(require, "mason-lspconfig.mappings")
  if not ok_mappings then
    return "unknown"
  end
  local ok_map, mason_map = pcall(mappings.get_mason_map)
  if not ok_map or type(mason_map) ~= "table" or type(mason_map.lspconfig_to_package) ~= "table" then
    return "unknown"
  end
  local pkg = mason_map.lspconfig_to_package[server]
  if not pkg then
    return "unknown"
  end
  local ok_registry, registry = pcall(require, "mason-registry")
  if not ok_registry then
    return "unknown"
  end
  local ok_check, installed = pcall(registry.is_installed, pkg)
  if not ok_check or type(installed) ~= "boolean" then
    return "unknown"
  end
  return installed and "installed" or "missing"
end

local function inspect_server_state(buf, ft, server)
  local attached_names = {}
  local ok_clients, clients = pcall(vim.lsp.get_clients, { bufnr = buf })
  if ok_clients and type(clients) == "table" then
    for _, client in ipairs(clients) do
      if client.name then
        attached_names[client.name] = true
      end
    end
  end

  -- Always resolve the recommended primary server before checking alternatives
  -- so an active alternative never masks an already-installed primary server.
  if attached_names[server] then
    return { primary = "attached", unknown = false }
  end
  if vim.lsp.is_enabled and vim.lsp.is_enabled(server) then
    return { primary = "enabled", unknown = false }
  end
  local primary_mason = mason_install_state(server)
  if primary_mason == "installed" then
    return { primary = "installed", unknown = false }
  end

  local primary_unknown = (primary_mason == "unknown")
  for _, alt in ipairs(M.alternatives[server] or {}) do
    if not alt.filetypes or vim.list_contains(alt.filetypes, ft) then
      if attached_names[alt.name] then
        return { alternative = alt.name, unknown = primary_unknown }
      end
      if not alt.attach_only then
        if vim.lsp.is_enabled and vim.lsp.is_enabled(alt.name) then
          return { alternative = alt.name, unknown = primary_unknown }
        end
        if mason_install_state(alt.name) == "installed" then
          return { alternative = alt.name, unknown = primary_unknown }
        end
      end
    end
  end

  return { unknown = primary_unknown }
end

function M.maybe_notify(buf)
  local reason, ft = buffer_ineligible_reason(buf)
  if reason then
    return
  end
  local server = M.recommended[ft]
  if not server or notified[server] then
    return
  end
  local state = inspect_server_state(buf, ft, server)
  if state.primary or state.alternative or state.unknown then
    return
  end
  notified[server] = true
  local msg = ("Recommended LSP: %s (Space l i or :LspSetup)"):format(server)
  local limit = vim.v.echospace
  if type(limit) == "number" and limit > 0 and #msg > limit then
    msg = limit > 3 and (msg:sub(1, limit - 3) .. "...") or msg:sub(1, limit)
  end
  vim.notify(msg, vim.log.levels.INFO)
end

local function run_lsp_install(args)
  vim.api.nvim_cmd({ cmd = "LspInstall", args = args }, {})
end

function M.install_recommended(opts)
  opts = opts or {}
  local buf = vim.api.nvim_get_current_buf()
  local reason, ft = buffer_ineligible_reason(buf)
  if reason == "special" then
    vim.notify("Cannot install an LSP for a special buffer. Switch to a source file or use :Mason.", vim.log.levels.INFO)
    return
  elseif reason == "bigfile" then
    vim.notify("LSP is disabled for bigfile buffers. Use :LspInstall <server> or :Mason directly if needed.", vim.log.levels.INFO)
    return
  elseif reason == "empty" then
    vim.notify("No filetype detected for this buffer. Use :LspInstall <server> or :Mason.", vim.log.levels.INFO)
    return
  elseif reason == "invalid" then
    return
  end

  if vim.fn.exists(":LspInstall") ~= 2 then
    vim.notify(
      "Mason LSP installer (:LspInstall) is unavailable. Check :MasonLog or :checkhealth mason.",
      vim.log.levels.WARN
    )
    return
  end

  local server = M.recommended[ft]
  if not server then
    run_lsp_install({})
    return
  end

  local state = inspect_server_state(buf, ft, server)
  if state.primary then
    vim.notify(
      ("Recommended LSP '%s' for %s is already active or installed. Use :LspInstall to pick another."):format(server, ft),
      vim.log.levels.INFO
    )
    return
  end
  if state.unknown then
    vim.notify(
      ("Mason registry is unavailable; cannot check '%s'. Run :Mason or :checkhealth mason."):format(server),
      vim.log.levels.WARN
    )
    return
  end
  if opts.bang then
    run_lsp_install({ server })
    return
  end

  local recommended_label = state.alternative
    and ("Install %s anyway (%s is already active or installed)"):format(server, state.alternative)
    or ("Install %s (recommended for %s)"):format(server, ft)
  local choices = {
    { action = "recommended", label = recommended_label },
    { action = "all", label = "Choose another server (:LspInstall)" },
  }
  vim.ui.select(choices, {
    prompt = ("LSP for %s:"):format(ft),
    format_item = function(item)
      return item.label
    end,
  }, function(choice)
    if not choice then
      return
    end
    if choice.action == "recommended" then
      run_lsp_install({ server })
    elseif choice.action == "all" then
      if vim.api.nvim_get_current_buf() ~= buf or not vim.api.nvim_buf_is_valid(buf) or vim.bo[buf].filetype ~= ft then
        vim.notify(
          "Current buffer changed before selecting a server; rerun :LspSetup in the target buffer.",
          vim.log.levels.INFO
        )
        return
      end
      run_lsp_install(ft == "tf" and { "terraform" } or {})
    end
  end)
end

local function check_visible_buffers()
  local seen = {}
  for _, win in ipairs(vim.api.nvim_tabpage_list_wins(0)) do
    if vim.api.nvim_win_is_valid(win) then
      local buf = vim.api.nvim_win_get_buf(win)
      if not seen[buf] and vim.api.nvim_buf_is_loaded(buf) then
        seen[buf] = true
        M.maybe_notify(buf)
      end
    end
  end
end

function M.setup()
  vim.api.nvim_create_user_command("LspSetup", function(cmd_opts)
    M.install_recommended({ bang = cmd_opts.bang })
  end, {
    bang = true,
    desc = "Install recommended LSP server for current filetype",
  })

  local function schedule_notify(buf)
    if not M._has_ui() or not vim.api.nvim_buf_is_valid(buf) then
      return
    end
    local ft = vim.bo[buf].filetype
    vim.schedule(function()
      if vim.api.nvim_buf_is_valid(buf)
        and vim.api.nvim_buf_is_loaded(buf)
        and vim.bo[buf].filetype == ft
        and is_buf_visible_in_current_tab(buf)
      then
        M.maybe_notify(buf)
      end
    end)
  end

  local group = vim.api.nvim_create_augroup("UserLspRecommend", { clear = true })
  vim.api.nvim_create_autocmd({ "FileType", "BufEnter" }, {
    group = group,
    pattern = "*",
    callback = function(args)
      schedule_notify(args.buf)
    end,
  })

  if not registry_listener_registered then
    local ok_registry, registry = pcall(require, "mason-registry")
    if ok_registry and type(registry.on) == "function" then
      registry_listener_registered = true
      registry:on("update:success", function()
        if M._has_ui() then
          vim.schedule(check_visible_buffers)
        end
      end)
    end
  end

  if M._has_ui() then
    vim.schedule(check_visible_buffers)
  end
end

return M
