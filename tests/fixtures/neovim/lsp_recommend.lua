local languages = require("config.languages")
local default_servers = {}
for _, specifier in ipairs(languages.lsp) do
  local server = specifier:match("^([^@]+)@")
  assert(server, "default LSP must include @version: " .. specifier)
  default_servers[server] = true
end

local function fresh_lsp(opts)
  opts = opts or {}
  package.loaded["config.lsp"] = nil
  package.loaded["mason-lspconfig.mappings"] = nil
  package.loaded["mason-registry"] = nil

  local registry_listeners = {}

  if opts.no_mappings then
    package.preload["mason-lspconfig.mappings"] = function()
      error("simulated missing mason-lspconfig.mappings")
    end
  else
    package.preload["mason-lspconfig.mappings"] = function()
      return {
        get_mason_map = function()
          if opts.map_error then
            error("simulated get_mason_map failure")
          end
          return {
            lspconfig_to_package = opts.lspconfig_to_package or {
              vtsls = "vtsls",
              ts_ls = "typescript-language-server",
              denols = "deno",
              gopls = "gopls",
              rust_analyzer = "rust-analyzer",
              clangd = "clangd",
              ccls = "ccls",
              ruby_lsp = "ruby-lsp",
              solargraph = "solargraph",
              sqlls = "sqlls",
              postgres_lsp = "postgres-language-server",
              texlab = "texlab",
              ltex = "ltex-ls",
              terraformls = "terraform-ls",
              tofu_ls = "tofu-ls",
              docker_compose_language_service = "docker-compose-language-service",
              helm_ls = "helm-ls",
              yamlls = "yaml-language-server",
            },
          }
        end,
      }
    end
  end

  if opts.no_registry then
    package.preload["mason-registry"] = function()
      error("simulated missing mason-registry")
    end
  else
    package.preload["mason-registry"] = function()
      return {
        is_installed = function(pkg)
          if opts.registry_error then
            error("simulated registry.is_installed failure")
          end
          return (opts.installed or {})[pkg] == true
        end,
        on = function(_, event, cb)
          registry_listeners[event] = registry_listeners[event] or {}
          table.insert(registry_listeners[event], cb)
        end,
        emit = function(_, event, ...)
          for _, cb in ipairs(registry_listeners[event] or {}) do
            cb(...)
          end
        end,
      }
    end
  end

  local lsp = require("config.lsp")
  if opts.has_ui ~= nil then
    lsp._has_ui = function()
      return opts.has_ui
    end
  end

  local state = {
    notifications = {},
    installs = {},
    select_calls = 0,
    emit_registry = function(event, ...)
      local reg = require("mason-registry")
      reg:emit(event, ...)
    end,
  }
  local orig_notify = vim.notify
  local orig_select = vim.ui.select
  local orig_get_clients = vim.lsp.get_clients
  local orig_is_enabled = vim.lsp.is_enabled

  vim.notify = function(msg, level)
    table.insert(state.notifications, { msg = msg, level = level })
  end
  vim.ui.select = function(items, select_opts, on_choice)
    state.select_calls = state.select_calls + 1
    state.last_select_items = items
    state.last_select_opts = select_opts
    if opts.on_select then
      opts.on_select(items, on_choice)
    else
      on_choice(nil)
    end
  end
  vim.lsp.get_clients = function(filter)
    return opts.clients and opts.clients(filter) or {}
  end
  vim.lsp.is_enabled = function(name)
    return (opts.enabled or {})[name] == true
  end

  pcall(vim.api.nvim_del_user_command, "LspInstall")
  if not opts.no_lsp_install_cmd then
    vim.api.nvim_create_user_command("LspInstall", function(cmd_opts)
      table.insert(state.installs, cmd_opts.fargs)
    end, { nargs = "*" })
  end

  function state.flush()
    local done = false
    vim.schedule(function()
      done = true
    end)
    assert(vim.wait(1000, function()
      return done
    end, 5), "timed out waiting for scheduled callbacks")
  end

  function state.restore()
    vim.notify = orig_notify
    vim.ui.select = orig_select
    vim.lsp.get_clients = orig_get_clients
    vim.lsp.is_enabled = orig_is_enabled
    pcall(vim.api.nvim_del_user_command, "LspInstall")
    pcall(vim.api.nvim_del_user_command, "LspSetup")
    pcall(vim.api.nvim_del_augroup_by_name, "UserLspRecommend")
    package.preload["mason-lspconfig.mappings"] = nil
    package.preload["mason-registry"] = nil
    package.loaded["mason-lspconfig.mappings"] = nil
    package.loaded["mason-registry"] = nil
    package.loaded["config.lsp"] = nil
  end

  return lsp, state
end

-- 1. Validate recommended mapping table and alternatives.
do
  local lsp = require("config.lsp")
  local count = 0
  for ft, server in pairs(lsp.recommended) do
    count = count + 1
    assert(type(ft) == "string" and ft ~= "", "invalid filetype key: " .. vim.inspect(ft))
    assert(type(server) == "string" and server ~= "", "invalid server name for " .. ft)
    assert(not default_servers[server], "recommended server duplicates default LSP: " .. server)
    assert(lsp.server_for(ft) == server, "server_for mismatch for " .. ft)
  end
  assert(count > 0, "recommended mapping must not be empty")
  for primary, alts in pairs(lsp.alternatives) do
    assert(type(primary) == "string" and primary ~= "", "invalid alternative owner: " .. vim.inspect(primary))
    assert(type(alts) == "table" and #alts > 0, "empty alternatives for " .. primary)
    for _, alt in ipairs(alts) do
      assert(type(alt) == "table" and type(alt.name) == "string" and alt.name ~= "",
        "invalid alternative entry for " .. primary)
      assert(not default_servers[alt.name], "alternative duplicates default LSP: " .. alt.name)
    end
  end
end

-- 2. Validate plugins/lsp.lua command, keymap, terraformls merge/dedup, and Mason setup failure propagation.
do
  local target
  for _, spec in ipairs(require("plugins.lsp")) do
    if spec[1] == "mason-org/mason-lspconfig.nvim" then
      target = spec
    end
  end
  assert(target, "mason-lspconfig spec is missing")
  assert(vim.list_contains(target.cmd, "LspSetup"), "mason-lspconfig cmd must include LspSetup")

  local found_key = false
  for _, key in ipairs(target.keys or {}) do
    if key[1] == "<leader>li" then
      found_key = true
      assert(key[2] == "<cmd>LspSetup<CR>", "unexpected <leader>li rhs: " .. tostring(key[2]))
    end
  end
  assert(found_key, "mason-lspconfig keys must include <leader>li")

  local function run_target_config(existing_fts, mlsp_setup_fn)
    local orig_config = vim.lsp.config
    local orig_blink_preload = package.preload["blink.cmp"]
    local orig_blink_loaded = package.loaded["blink.cmp"]
    local orig_mlsp_preload = package.preload["mason-lspconfig"]
    local orig_mlsp_loaded = package.loaded["mason-lspconfig"]
    local captured = {}
    local existing_tf = { filetypes = existing_fts }
    vim.lsp.config = setmetatable({ terraformls = existing_tf }, {
      __call = function(_, name, cfg)
        captured[name] = cfg
      end,
    })
    package.loaded["blink.cmp"] = nil
    package.loaded["mason-lspconfig"] = nil
    package.preload["blink.cmp"] = function()
      return { get_lsp_capabilities = function() return {} end }
    end
    package.preload["mason-lspconfig"] = function()
      return { setup = mlsp_setup_fn }
    end
    local ok, err = pcall(target.config)
    local has_lsp_setup = vim.fn.exists(":LspSetup") == 2
    vim.lsp.config = orig_config
    package.preload["blink.cmp"] = orig_blink_preload
    package.loaded["blink.cmp"] = orig_blink_loaded
    package.preload["mason-lspconfig"] = orig_mlsp_preload
    package.loaded["mason-lspconfig"] = orig_mlsp_loaded
    package.loaded["config.lsp"] = nil
    pcall(vim.api.nvim_del_user_command, "LspSetup")
    pcall(vim.api.nvim_del_augroup_by_name, "UserLspRecommend")
    return ok, err, captured, existing_tf, has_lsp_setup
  end

  local ok, _, captured, existing_tf, has_cmd = run_target_config({ "terraform", "terraform-vars", "hcl" }, function() end)
  assert(ok and has_cmd, "target.config must succeed and register :LspSetup")
  assert(captured.terraformls and vim.list_contains(captured.terraformls.filetypes, "hcl"),
    "terraformls must preserve existing filetypes: " .. vim.inspect(captured.terraformls))
  assert(vim.list_contains(captured.terraformls.filetypes, "tf"),
    "terraformls must append tf filetype: " .. vim.inspect(captured.terraformls))
  assert(not vim.list_contains(existing_tf.filetypes, "tf"),
    "terraformls merge must not mutate existing config table")

  -- When tf is already present, do not duplicate it.
  ok, _, captured = run_target_config({ "terraform", "tf" }, function() end)
  assert(ok, "target.config failed with existing tf")
  local tf_count = 0
  for _, ft in ipairs(captured.terraformls.filetypes) do
    if ft == "tf" then tf_count = tf_count + 1 end
  end
  assert(tf_count == 1, "terraformls must not duplicate tf: " .. vim.inspect(captured.terraformls.filetypes))

  -- Mason setup failure must still propagate while registering :LspSetup.
  local fail_ok, fail_err, _, _, fail_has_cmd = run_target_config(
    { "terraform", "terraform-vars" },
    function() error("simulated mason-lspconfig setup error") end
  )
  assert(not fail_ok and tostring(fail_err):find("simulated mason-lspconfig setup error", 1, true),
    "Mason setup error must propagate: " .. tostring(fail_err))
  assert(fail_has_cmd, ":LspSetup must still be registered when mason-lspconfig.setup() fails")
end

-- 3. Headless setup() (default _has_ui == false) emits no notifications.
do
  local lsp, state = fresh_lsp({})
  assert(lsp._has_ui() == false, "headless test should report no UI")
  local buf = vim.api.nvim_create_buf(true, false)
  vim.api.nvim_set_current_buf(buf)
  vim.bo[buf].filetype = "go"
  lsp.setup()
  state.flush()
  vim.bo[buf].filetype = "rust"
  state.flush()
  assert(#state.notifications == 0, "headless mode must not notify: " .. vim.inspect(state.notifications))
  state.restore()
  vim.api.nvim_buf_delete(buf, { force = true })
end

-- 4. One-time notification per recommended server, visible-only startup, and BufEnter for hidden buffer.
do
  local lsp, state = fresh_lsp({ has_ui = true })
  local visible_buf = vim.api.nvim_create_buf(true, false)
  local hidden_buf = vim.api.nvim_create_buf(true, false)
  vim.bo[hidden_buf].filetype = "rust"
  vim.api.nvim_set_current_buf(visible_buf)
  vim.bo[visible_buf].filetype = "terraform"
  lsp.setup()
  state.flush()
  assert(#state.notifications == 1, "only visible buffer must notify on startup: " .. vim.inspect(state.notifications))
  assert(state.notifications[1].msg:find("Recommended LSP: terraformls", 1, true),
    "unexpected notice wording: " .. state.notifications[1].msg)

  -- Hidden buffer receiving FileType AFTER setup must not notify or consume notified[server].
  local late_hidden = vim.api.nvim_create_buf(true, false)
  vim.bo[late_hidden].filetype = "go"
  state.flush()
  assert(#state.notifications == 1, "hidden buffer FileType after setup must not notify")

  -- Entering the hidden buffers triggers BufEnter notifications.
  vim.cmd("buffer " .. hidden_buf)
  state.flush()
  assert(#state.notifications == 2 and state.notifications[2].msg:find("rust_analyzer", 1, true),
    "hidden buffer must notify on BufEnter: " .. vim.inspect(state.notifications))

  vim.cmd("buffer " .. late_hidden)
  state.flush()
  assert(#state.notifications == 3 and state.notifications[3].msg:find("gopls", 1, true),
    "late hidden buffer must notify on BufEnter: " .. vim.inspect(state.notifications))

  local ts_buf = vim.api.nvim_create_buf(true, false)
  vim.api.nvim_set_current_buf(ts_buf)
  vim.bo[ts_buf].filetype = "typescript"
  state.flush()
  assert(#state.notifications == 4, "typescript must notify once: " .. vim.inspect(state.notifications))
  assert(state.notifications[4].msg:find("Recommended LSP: vtsls", 1, true))
  assert(state.notifications[4].msg:find(":LspSetup", 1, true))
  assert(state.notifications[4].msg:find("Space l i", 1, true))

  local tsx_buf = vim.api.nvim_create_buf(true, false)
  vim.api.nvim_set_current_buf(tsx_buf)
  vim.bo[tsx_buf].filetype = "typescriptreact"
  state.flush()
  assert(#state.notifications == 4, "same recommended server must not notify again for typescriptreact")

  state.restore()
  for _, b in ipairs({ visible_buf, hidden_buf, late_hidden, ts_buf, tsx_buf }) do
    vim.api.nvim_buf_delete(b, { force = true })
  end
end

-- 4b. Narrow terminal clamps notice to vim.v.echospace to avoid Press ENTER.
do
  local lsp, state = fresh_lsp({ has_ui = true })
  local orig_columns = vim.o.columns
  vim.o.columns = 40
  local buf = vim.api.nvim_create_buf(true, false)
  vim.bo[buf].filetype = "yaml.docker-compose"
  lsp.maybe_notify(buf)
  local limit = vim.v.echospace
  vim.o.columns = orig_columns
  assert(#state.notifications == 1, "expected notice on narrow terminal")
  assert(limit > 0 and #state.notifications[1].msg <= limit,
    ("notice exceeded echospace (%d > %d): %s"):format(#state.notifications[1].msg, limit, state.notifications[1].msg))
  state.restore()
  vim.api.nvim_buf_delete(buf, { force = true })
end

-- 5. Generic/auxiliary servers must NOT suppress specialized recommendations.
do
  local lsp, state = fresh_lsp({
    has_ui = true,
    enabled = { yamlls = true },
    clients = function() return { { id = 1, name = "yamlls" } } end,
  })
  local compose_buf = vim.api.nvim_create_buf(true, false)
  vim.bo[compose_buf].filetype = "yaml.docker-compose"
  lsp.maybe_notify(compose_buf)
  local helm_buf = vim.api.nvim_create_buf(true, false)
  vim.bo[helm_buf].filetype = "yaml.helm-values"
  lsp.maybe_notify(helm_buf)
  assert(#state.notifications == 2,
    "yamlls must not block docker-compose or helm recommendations: " .. vim.inspect(state.notifications))
  assert(state.notifications[1].msg:find("docker_compose_language_service", 1, true))
  assert(state.notifications[2].msg:find("helm_ls", 1, true))
  state.restore()
  vim.api.nvim_buf_delete(compose_buf, { force = true })
  vim.api.nvim_buf_delete(helm_buf, { force = true })

  lsp, state = fresh_lsp({
    has_ui = true,
    enabled = { eslint = true, tailwindcss = true, biome = true, tflint = true, ltex = true },
    clients = function()
      return {
        { id = 1, name = "eslint" },
        { id = 2, name = "tailwindcss" },
        { id = 3, name = "biome" },
        { id = 4, name = "tflint" },
        { id = 5, name = "ltex" },
      }
    end,
  })
  local ts_buf = vim.api.nvim_create_buf(true, false)
  vim.bo[ts_buf].filetype = "typescript"
  lsp.maybe_notify(ts_buf)
  local tf_buf = vim.api.nvim_create_buf(true, false)
  vim.bo[tf_buf].filetype = "terraform"
  lsp.maybe_notify(tf_buf)
  local tex_buf = vim.api.nvim_create_buf(true, false)
  vim.bo[tex_buf].filetype = "tex"
  lsp.maybe_notify(tex_buf)
  assert(#state.notifications == 3,
    "auxiliary servers (including ltex) must not block vtsls/terraformls/texlab: " .. vim.inspect(state.notifications))
  state.restore()
  vim.api.nvim_buf_delete(ts_buf, { force = true })
  vim.api.nvim_buf_delete(tf_buf, { force = true })
  vim.api.nvim_buf_delete(tex_buf, { force = true })
end

-- 6. Filetype-scoped alternatives and attach_only behavior (denols).
do
  local lsp, state = fresh_lsp({
    has_ui = true,
    installed = { ["postgres-language-server"] = true, ccls = true, solargraph = true, deno = true, ["tofu-ls"] = true },
    enabled = { postgres_lsp = true, ccls = true, solargraph = true, denols = true, tofu_ls = true },
  })
  local cases = {
    { ft = "mysql", want = "sqlls" },
    { ft = "cuda", want = "clangd" },
    { ft = "eruby", want = "ruby_lsp" },
    { ft = "typescript", want = "vtsls" },
    { ft = "tf", want = "terraformls" },
  }
  local bufs = {}
  for i, case in ipairs(cases) do
    local b = vim.api.nvim_create_buf(true, false)
    bufs[i] = b
    vim.bo[b].filetype = case.ft
    lsp.maybe_notify(b)
  end
  assert(#state.notifications == #cases,
    "mismatched/attach-only alternatives must not block recommendations: " .. vim.inspect(state.notifications))
  for i, case in ipairs(cases) do
    assert(state.notifications[i].msg:find(case.want, 1, true),
      "expected " .. case.want .. " for " .. case.ft)
  end
  -- On terraform (not tf), tofu_ls DOES satisfy terraformls.
  local tf_buf = vim.api.nvim_create_buf(true, false)
  vim.bo[tf_buf].filetype = "terraform"
  lsp.maybe_notify(tf_buf)
  assert(#state.notifications == #cases, "tofu_ls must suppress terraformls on terraform")
  state.restore()
  for _, b in ipairs(bufs) do vim.api.nvim_buf_delete(b, { force = true }) end
  vim.api.nvim_buf_delete(tf_buf, { force = true })

  -- When denols IS actually attached to the buffer, suppress vtsls recommendation.
  lsp, state = fresh_lsp({
    has_ui = true,
    clients = function() return { { id = 1, name = "denols" } } end,
  })
  local ts_buf = vim.api.nvim_create_buf(true, false)
  vim.bo[ts_buf].filetype = "typescript"
  lsp.maybe_notify(ts_buf)
  assert(#state.notifications == 0, "attached denols must suppress vtsls recommendation")
  state.restore()
  vim.api.nvim_buf_delete(ts_buf, { force = true })
end

-- 7. Primary server precedence when both primary and alternative exist.
do
  -- Primary installed + alternative attached / enabled: neither :LspSetup nor :LspSetup! reinstalls.
  for _, mode in ipairs({ "attached", "enabled" }) do
    local lsp, state = fresh_lsp({
      installed = { vtsls = true },
      clients = function()
        return mode == "attached" and { { id = 1, name = "ts_ls" } } or {}
      end,
      enabled = (mode == "enabled") and { ts_ls = true } or {},
    })
    local buf = vim.api.nvim_create_buf(true, false)
    vim.api.nvim_set_current_buf(buf)
    vim.bo[buf].filetype = "typescript"
    lsp.setup()
    vim.cmd("LspSetup")
    vim.cmd("LspSetup!")
    assert(#state.installs == 0 and state.select_calls == 0,
      "installed primary must not be masked by " .. mode .. " alternative")
    state.restore()
    vim.api.nvim_buf_delete(buf, { force = true })
  end

  -- Both attached in either client order: neither :LspSetup nor :LspSetup! reinstalls.
  for _, order in ipairs({
    { { id = 1, name = "ts_ls" }, { id = 2, name = "vtsls" } },
    { { id = 1, name = "vtsls" }, { id = 2, name = "ts_ls" } },
  }) do
    local lsp, state = fresh_lsp({
      clients = function() return order end,
    })
    local buf = vim.api.nvim_create_buf(true, false)
    vim.api.nvim_set_current_buf(buf)
    vim.bo[buf].filetype = "typescript"
    lsp.setup()
    vim.cmd("LspSetup")
    vim.cmd("LspSetup!")
    assert(#state.installs == 0 and state.select_calls == 0,
      "attached primary must win regardless of client order")
    state.restore()
    vim.api.nvim_buf_delete(buf, { force = true })
  end
end

-- 8. Suppression cases: matching attached client, installed, enabled, alternative enabled, buftype, bigfile, empty, unmapped.
do
  local lsp, state = fresh_lsp({
    has_ui = true,
    clients = function() return { { id = 1, name = "gopls" } } end,
  })
  local buf = vim.api.nvim_create_buf(true, false)
  vim.bo[buf].filetype = "go"
  lsp.maybe_notify(buf)
  assert(#state.notifications == 0, "matching attached LSP must suppress notification")
  state.restore()
  vim.api.nvim_buf_delete(buf, { force = true })

  lsp, state = fresh_lsp({ has_ui = true, installed = { gopls = true } })
  buf = vim.api.nvim_create_buf(true, false)
  vim.bo[buf].filetype = "go"
  lsp.maybe_notify(buf)
  assert(#state.notifications == 0, "installed recommended LSP must suppress notification")
  state.restore()
  vim.api.nvim_buf_delete(buf, { force = true })

  lsp, state = fresh_lsp({ has_ui = true, enabled = { vtsls = true } })
  buf = vim.api.nvim_create_buf(true, false)
  vim.bo[buf].filetype = "typescript"
  lsp.maybe_notify(buf)
  assert(#state.notifications == 0, "enabled recommended LSP must suppress notification")
  state.restore()
  vim.api.nvim_buf_delete(buf, { force = true })

  lsp, state = fresh_lsp({ has_ui = true, enabled = { ts_ls = true } })
  buf = vim.api.nvim_create_buf(true, false)
  vim.bo[buf].filetype = "typescript"
  lsp.maybe_notify(buf)
  assert(#state.notifications == 0, "enabled equivalent alternative LSP must suppress notification")
  state.restore()
  vim.api.nvim_buf_delete(buf, { force = true })

  lsp, state = fresh_lsp({ has_ui = true })
  buf = vim.api.nvim_create_buf(true, false)
  vim.bo[buf].buftype = "nofile"
  vim.bo[buf].filetype = "go"
  lsp.maybe_notify(buf)
  vim.bo[buf].buftype = ""
  for _, ft in ipairs({ "bigfile", "", "unknownlang" }) do
    vim.bo[buf].filetype = ft
    lsp.maybe_notify(buf)
  end
  assert(#state.notifications == 0, "non-file, bigfile, empty, and unmapped buffers must not notify")
  state.restore()
  vim.api.nvim_buf_delete(buf, { force = true })
end

-- 9. Scheduled FileType safety: unloaded, deleted, or filetype-changed buffer does not notify.
do
  local lsp, state = fresh_lsp({ has_ui = true })
  lsp.setup()
  local buf_del = vim.api.nvim_create_buf(true, false)
  vim.bo[buf_del].filetype = "go"
  vim.api.nvim_buf_delete(buf_del, { force = true })

  local buf_chg = vim.api.nvim_create_buf(true, false)
  vim.bo[buf_chg].filetype = "go"
  vim.bo[buf_chg].filetype = "markdown"

  local buf_unload = vim.api.nvim_create_buf(true, false)
  vim.bo[buf_unload].filetype = "rust"
  vim.api.nvim_buf_delete(buf_unload, { unload = true, force = true })

  state.flush()
  assert(#state.notifications == 0,
    "deleted/changed/unloaded buffers must not notify: " .. vim.inspect(state.notifications))
  state.restore()
  if vim.api.nvim_buf_is_valid(buf_chg) then
    vim.api.nvim_buf_delete(buf_chg, { force = true })
  end
  if vim.api.nvim_buf_is_valid(buf_unload) then
    vim.api.nvim_buf_delete(buf_unload, { force = true })
  end
end

-- 10. Mason failure states: auto-notify skips silently without locking; :LspSetup warns.
for _, case in ipairs({
  { name = "missing mappings", opts = { has_ui = true, no_mappings = true } },
  { name = "missing registry", opts = { has_ui = true, no_registry = true } },
  { name = "map error", opts = { has_ui = true, map_error = true } },
  { name = "registry error", opts = { has_ui = true, registry_error = true } },
}) do
  local lsp, state = fresh_lsp(case.opts)
  local buf = vim.api.nvim_create_buf(true, false)
  vim.api.nvim_set_current_buf(buf)
  vim.bo[buf].filetype = "go"
  lsp.setup()
  lsp.maybe_notify(buf)
  assert(#state.notifications == 0, case.name .. ": maybe_notify must skip silently")

  vim.cmd("LspSetup")
  assert(#state.installs == 0, case.name .. ": LspSetup must not call :LspInstall")
  assert(#state.notifications == 1 and state.notifications[1].level == vim.log.levels.WARN,
    case.name .. ": LspSetup must warn: " .. vim.inspect(state.notifications))
  state.restore()
  vim.api.nvim_buf_delete(buf, { force = true })
end

-- Alternative enabled + Mason mapping error: both :LspSetup and :LspSetup! warn instead of installing.
do
  local lsp, state = fresh_lsp({ has_ui = true, enabled = { ts_ls = true }, map_error = true })
  local buf = vim.api.nvim_create_buf(true, false)
  vim.api.nvim_set_current_buf(buf)
  vim.bo[buf].filetype = "typescript"
  lsp.setup()
  vim.cmd("LspSetup")
  vim.cmd("LspSetup!")
  assert(#state.installs == 0 and state.select_calls == 0,
    "Mason error must block :LspSetup and :LspSetup! even when alternative is enabled")
  assert(#state.notifications == 2
    and state.notifications[1].level == vim.log.levels.WARN
    and state.notifications[2].level == vim.log.levels.WARN,
    "expected two WARN notices: " .. vim.inspect(state.notifications))
  state.restore()
  vim.api.nvim_buf_delete(buf, { force = true })
end

-- Registry update:success re-checks visible buffer after initial unknown state.
do
  local lsp, state = fresh_lsp({ has_ui = true, registry_error = true })
  local buf = vim.api.nvim_create_buf(true, false)
  vim.api.nvim_set_current_buf(buf)
  vim.bo[buf].filetype = "go"
  lsp.setup()
  state.flush()
  assert(#state.notifications == 0, "initial unknown state must not notify")

  -- Replace registry check behavior via module table mutation while keeping listener.
  local reg = require("mason-registry")
  reg.is_installed = function() return false end
  state.emit_registry("update:success", {})
  state.flush()
  assert(#state.notifications == 1 and state.notifications[1].msg:find("gopls", 1, true),
    "registry update:success must re-check visible buffer: " .. vim.inspect(state.notifications))
  state.restore()
  vim.api.nvim_buf_delete(buf, { force = true })
end

-- Missing :LspInstall command warns without throwing.
do
  local lsp, state = fresh_lsp({ no_lsp_install_cmd = true })
  local buf = vim.api.nvim_create_buf(true, false)
  vim.api.nvim_set_current_buf(buf)
  vim.bo[buf].filetype = "go"
  lsp.setup()
  vim.cmd("LspSetup")
  assert(#state.notifications == 1 and state.notifications[1].level == vim.log.levels.WARN,
    "missing :LspInstall must warn cleanly: " .. vim.inspect(state.notifications))
  state.restore()
  vim.api.nvim_buf_delete(buf, { force = true })
end

-- 11. :LspSetup / install_recommended behaviors.
do
  local lsp, state = fresh_lsp({
    on_select = function(items, on_choice) on_choice(items[1]) end,
  })
  local buf = vim.api.nvim_create_buf(true, false)
  vim.api.nvim_set_current_buf(buf)
  vim.bo[buf].filetype = "go"
  lsp.setup()
  vim.cmd("LspSetup")
  assert(state.select_calls == 1 and vim.deep_equal(state.installs, { { "gopls" } }))
  state.restore()
  vim.api.nvim_buf_delete(buf, { force = true })

  -- Alternative enabled (ts_ls on typescript): prompt warns; :LspSetup! installs vtsls directly.
  lsp, state = fresh_lsp({
    enabled = { ts_ls = true },
    on_select = function(items, on_choice)
      assert(items[1].label:find("Install vtsls anyway", 1, true) and items[1].label:find("ts_ls", 1, true),
        "unexpected alternative label: " .. tostring(items[1].label))
      on_choice(items[1])
    end,
  })
  buf = vim.api.nvim_create_buf(true, false)
  vim.api.nvim_set_current_buf(buf)
  vim.bo[buf].filetype = "typescript"
  lsp.setup()
  vim.cmd("LspSetup")
  assert(state.select_calls == 1 and vim.deep_equal(state.installs, { { "vtsls" } }))
  vim.cmd("LspSetup!")
  assert(state.select_calls == 1 and vim.deep_equal(state.installs, { { "vtsls" }, { "vtsls" } }),
    ":LspSetup! must install vtsls directly when only alternative ts_ls is active")
  state.restore()
  vim.api.nvim_buf_delete(buf, { force = true })

  -- Option 2 on normal ft and tf.
  lsp, state = fresh_lsp({
    on_select = function(items, on_choice) on_choice(items[2]) end,
  })
  buf = vim.api.nvim_create_buf(true, false)
  vim.api.nvim_set_current_buf(buf)
  vim.bo[buf].filetype = "go"
  lsp.setup()
  vim.cmd("LspSetup")
  assert(vim.deep_equal(state.installs, { {} }))
  state.restore()
  vim.api.nvim_buf_delete(buf, { force = true })

  lsp, state = fresh_lsp({
    on_select = function(items, on_choice) on_choice(items[2]) end,
  })
  buf = vim.api.nvim_create_buf(true, false)
  vim.api.nvim_set_current_buf(buf)
  vim.bo[buf].filetype = "tf"
  lsp.setup()
  vim.cmd("LspSetup")
  assert(vim.deep_equal(state.installs, { { "terraform" } }))
  state.restore()
  vim.api.nvim_buf_delete(buf, { force = true })

  -- Buffer switched while vim.ui.select is open.
  local other_buf = vim.api.nvim_create_buf(true, false)
  vim.bo[other_buf].filetype = "rust"
  lsp, state = fresh_lsp({
    on_select = function(items, on_choice)
      vim.api.nvim_set_current_buf(other_buf)
      on_choice(items[2])
    end,
  })
  buf = vim.api.nvim_create_buf(true, false)
  vim.api.nvim_set_current_buf(buf)
  vim.bo[buf].filetype = "go"
  lsp.setup()
  vim.cmd("LspSetup")
  assert(#state.installs == 0 and #state.notifications == 1 and state.notifications[1].msg:find("buffer changed", 1, true))
  state.restore()
  vim.api.nvim_buf_delete(buf, { force = true })

  lsp, state = fresh_lsp({
    on_select = function(items, on_choice)
      vim.api.nvim_set_current_buf(other_buf)
      on_choice(items[1])
    end,
  })
  buf = vim.api.nvim_create_buf(true, false)
  vim.api.nvim_set_current_buf(buf)
  vim.bo[buf].filetype = "go"
  lsp.setup()
  vim.cmd("LspSetup")
  assert(vim.deep_equal(state.installs, { { "gopls" } }))
  state.restore()
  vim.api.nvim_buf_delete(buf, { force = true })
  vim.api.nvim_buf_delete(other_buf, { force = true })

  -- Cancelled selection.
  lsp, state = fresh_lsp({
    on_select = function(_, on_choice) on_choice(nil) end,
  })
  buf = vim.api.nvim_create_buf(true, false)
  vim.api.nvim_set_current_buf(buf)
  vim.bo[buf].filetype = "go"
  lsp.setup()
  vim.cmd("LspSetup")
  assert(#state.installs == 0)
  state.restore()
  vim.api.nvim_buf_delete(buf, { force = true })

  -- :LspSetup! installs immediately without prompting.
  lsp, state = fresh_lsp({})
  buf = vim.api.nvim_create_buf(true, false)
  vim.api.nvim_set_current_buf(buf)
  vim.bo[buf].filetype = "go"
  lsp.setup()
  vim.cmd("LspSetup!")
  assert(state.select_calls == 0 and vim.deep_equal(state.installs, { { "gopls" } }))
  state.restore()
  vim.api.nvim_buf_delete(buf, { force = true })

  -- External server already enabled (Mason uninstalled): both :LspSetup and :LspSetup! skip install.
  lsp, state = fresh_lsp({ enabled = { gopls = true } })
  buf = vim.api.nvim_create_buf(true, false)
  vim.api.nvim_set_current_buf(buf)
  vim.bo[buf].filetype = "go"
  lsp.setup()
  vim.cmd("LspSetup")
  vim.cmd("LspSetup!")
  assert(#state.installs == 0 and state.select_calls == 0 and #state.notifications == 2)
  state.restore()
  vim.api.nvim_buf_delete(buf, { force = true })

  -- Already-installed recommended server notifies and skips install.
  lsp, state = fresh_lsp({ installed = { gopls = true } })
  buf = vim.api.nvim_create_buf(true, false)
  vim.api.nvim_set_current_buf(buf)
  vim.bo[buf].filetype = "go"
  lsp.setup()
  vim.cmd("LspSetup")
  assert(#state.installs == 0 and state.select_calls == 0 and #state.notifications == 1)
  state.restore()
  vim.api.nvim_buf_delete(buf, { force = true })

  -- Unmapped filetype delegates to :LspInstall.
  lsp, state = fresh_lsp({})
  buf = vim.api.nvim_create_buf(true, false)
  vim.api.nvim_set_current_buf(buf)
  vim.bo[buf].filetype = "unknownlang"
  lsp.setup()
  vim.cmd("LspSetup")
  assert(state.select_calls == 0 and vim.deep_equal(state.installs, { {} }))
  state.restore()
  vim.api.nvim_buf_delete(buf, { force = true })

  -- Special buffer, bigfile, and empty filetype notify skip reason without calling :LspInstall.
  lsp, state = fresh_lsp({})
  buf = vim.api.nvim_create_buf(true, false)
  vim.api.nvim_set_current_buf(buf)
  lsp.setup()

  vim.bo[buf].buftype = "nofile"
  vim.bo[buf].filetype = "go"
  vim.cmd("LspSetup")
  vim.bo[buf].buftype = ""

  vim.bo[buf].filetype = "bigfile"
  vim.cmd("LspSetup")

  vim.bo[buf].filetype = ""
  vim.cmd("LspSetup")

  assert(#state.installs == 0 and state.select_calls == 0 and #state.notifications == 3)
  assert(state.notifications[1].msg:find("special buffer", 1, true))
  assert(state.notifications[2].msg:find("bigfile", 1, true))
  assert(state.notifications[3].msg:find("No filetype", 1, true))
  state.restore()
  vim.api.nvim_buf_delete(buf, { force = true })
end

print("LSP recommendation: OK")
