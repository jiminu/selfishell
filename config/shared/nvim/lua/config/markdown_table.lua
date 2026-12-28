-- Markview owns the parser, preview modes and extmark cleanup. Only replace its
-- table renderer when a table is wider than the wrapped window.
local M = {}
local api = vim.api
local width = api.nvim_strwidth
local border = "MarkviewTableBorder"
local header = "MarkviewTableHeader"
local priority = 6000

local function viewport(buf)
  -- Extmarks are shared by all windows showing the same buffer.
  local cols, height = math.huge, math.huge
  for _, win in ipairs(vim.fn.win_findbuf(buf)) do
    if not vim.wo[win].wrap then return end
    cols = math.min(cols, api.nvim_win_get_width(win) - vim.fn.getwininfo(win)[1].textoff)
    height = math.min(height, api.nvim_win_get_height(win))
  end
  if cols == math.huge then return end
  -- Selfishell's scrollbar and minimap float over the right edge of the text.
  local map = package.loaded["scrollbar.minimap.renderer"]
  if map and map.is_visible() then
    cols = cols - require("scrollbar.minimap.config").get().width
  end
  return cols - (package.loaded.scrollbar and 1 or 0), height
end

local function wrap(text, limit)
  if width(text) <= limit then return { text } end
  local lines, line, used = {}, {}, 0
  local function flush()
    lines[#lines + 1] = table.concat(line)
    line, used = {}, 0
  end
  for spaces, word in text:gmatch("(%s*)(%S+)") do
    local size = width(word)
    if used > 0 and used + #spaces + size > limit then flush() end
    if size <= limit then
      if used > 0 then
        line[#line + 1], used = spaces, used + #spaces
      end
      line[#line + 1], used = word, used + size
    else
      -- Long identifiers and unspaced CJK text still need a hard break.
      for _, char in ipairs(vim.fn.split(word, [[\zs]])) do
        local w = width(char)
        if w > limit then return end
        if used + w > limit then flush() end
        line[#line + 1], used = char, used + w
      end
    end
  end
  flush()
  return lines
end

local function constrain_widths(widths, room)
  -- Reserve the natural width of short columns before sharing the rest.
  local order = {}
  for i = 1, #widths do order[i] = i end
  table.sort(order, function(a, b) return widths[a] < widths[b] end)
  local overflow = false
  for n, i in ipairs(order) do
    local share = math.floor(room / (#order - n + 1))
    if widths[i] > share then
      widths[i], overflow = share, true
    end
    room = room - widths[i]
  end
  return overflow
end

local function rule(widths, left, joint, right)
  local parts = {}
  for i, size in ipairs(widths) do parts[i] = ("─"):rep(size + 2) end
  return { { left .. table.concat(parts, joint) .. right, border } }
end

local function render_row(cells, widths, alignments, highlight)
  local height = 1
  for i, text in ipairs(cells) do
    cells[i] = wrap(text, widths[i])
    if not cells[i] then return end
    height = math.max(height, #cells[i])
  end
  local lines = {}
  for n = 1, height do
    local chunks = { { "│", border } }
    for i, cell in ipairs(cells) do
      local text = cell[n] or ""
      local space = widths[i] - width(text)
      local align = alignments[i]
      local left = align == "right" and space or align == "center" and math.floor(space / 2) or 0
      chunks[#chunks + 1] = { (" "):rep(left + 1) .. text .. (" "):rep(space - left + 1), highlight }
      chunks[#chunks + 1] = { "│", border }
    end
    lines[n] = chunks
  end
  return lines
end

-- Keep Markview's parsed tokens and inline formatter out of the layout code.
local function tokens(item, n)
  if n == 1 then return item.header end
  return item.rows[n - 2]
end

local function cell_text(buf, text)
  -- The pinned Markview uses character counts as byte offsets for bold
  -- italics, which can truncate UTF-8. Keep these cells verbatim.
  if text:find("[\\*_%[<&#=:$~`!]") and not text:find("***", 1, true) and not text:find("___", 1, true) then
    text = require("markview.renderers.markdown.tostring").tostring(buf, text)
  end
  return vim.trim(text):gsub("\t", " ")
end

local function table_data(buf, item, available)
  local count = #item.alignments
  -- One border per column, two spaces of padding and a final border.
  local room = available - 3 * count - 1
  if count == 0 or room < 2 * count or item.range.col_start ~= 0 then return end

  local rows, widths = {}, {}
  local overflow = false
  for n, line in ipairs(item.text) do
    if not overflow and width(line) > available then overflow = true end
    if n ~= 2 then
      local cells = {}
      for _, token in ipairs(tokens(item, n)) do
        if token.class == "column" then
          local i = #cells + 1
          cells[i] = cell_text(buf, token.text)
          widths[i] = math.max(widths[i] or 2, width(cells[i]))
        end
      end
      if #cells ~= count then return end
      rows[#rows + 1] = cells
    end
  end
  if constrain_widths(widths, room) or overflow then return rows, widths end
end

-- Count screen lines between two source rows, including the virtual lines
-- between them. A jump beyond the current page needs no overlap calculation.
local function distance(first, last, height)
  return api.nvim_win_text_height(0, {
    start_row = first - 1, start_vcol = 0,
    end_row = last - 1, end_vcol = 0,
    max_height = height * 2,
  }).all
end

local function reveal_row(line, previous, extra)
  local height = api.nvim_win_get_height(0)
  -- Update the view first. Before redraw winline() alone can miss the
  -- filler above the cursor, notably after G at the end of a table.
  vim.fn.winline()
  local view = vim.fn.winsaveview()
  local y = view.topfill + 1 + distance(view.topline, line, height)
  local scroll = y + extra - height
  if scroll <= 0 then return end

  -- Preserve unread lines of the preceding row when paging down.
  if previous and previous.line < line then
    local moved = distance(previous.line, line, height) + previous.y - y
    if moved < height then scroll = math.min(scroll, height - moved) end
  end
  vim.cmd("normal! " .. scroll .. vim.keycode("<C-e>"))
end

local function save_view()
  vim.w.selfishell_table_view = { buf = api.nvim_get_current_buf(), line = vim.fn.line("."), y = vim.fn.winline() }
end

local function follow_cursor(previous)
  if not vim.b.selfishell_wrapped_tables or not vim.wo.wrap or vim.fn.mode() ~= "n" then return end
  local buf = api.nvim_get_current_buf()
  local line = vim.fn.line(".")
  if previous and previous.buf ~= buf then previous = nil end
  if previous and previous.line == line and line < vim.fn.line("$") then return end
  local pos = { line - 1, 0 }
  local ns = require("markview.renderers.markdown").ns
  local marks = api.nvim_buf_get_extmarks(buf, ns, pos, pos, { type = "virt_lines", details = true })
  for _, mark in ipairs(marks) do
    local d = mark[4]
    if d.priority == priority and d.virt_lines then
      reveal_row(line, previous, #d.virt_lines)
      break
    end
  end
  save_view()
end

local function render(buf, item)
  local md = require("markview.renderers.markdown")
  local available, height = viewport(buf)
  if not available then return md.table(buf, item) end
  -- Large files are rendered once per visible window after a single clear.
  -- A top border at this position means another view already drew the table.
  local start = item.range.row_start
  local pos = { start, 0 }
  if #api.nvim_buf_get_extmarks(buf, md.ns, pos, pos, { type = "virt_lines", limit = 1 }) > 0 then
    table.insert(md.cache, item)
    return
  end
  local rows, widths = table_data(buf, item, available)
  if not rows then return md.table(buf, item) end

  -- Virtual lines cannot hold the cursor. Include the divider (or outer
  -- border) and leave two lines of context for overlapping page motions.
  for n, cells in ipairs(rows) do
    rows[n] = render_row(cells, widths, item.alignments, n == 1 and header or "Normal")
    if not rows[n] or #rows[n] + 1 > height - 2 then return md.table(buf, item) end
  end
  local divider = rule(widths, "├", "┼", "┤")
  local bottom = rule(widths, "╰", "┴", "╯")
  -- The header has a source separator. Body dividers follow the last
  -- wrapped line of each row, so they never interrupt a cell.
  table.insert(rows, 2, { #rows == 1 and bottom or divider })
  for n = 3, #rows do table.insert(rows[n], n == #rows and bottom or divider) end

  vim.b[buf].selfishell_wrapped_tables = true
  api.nvim_buf_set_extmark(buf, md.ns, start, 0, {
    virt_lines = { rule(widths, "╭", "┬", "╮") },
    virt_lines_above = true,
    undo_restore = false,
    invalidate = true,
  })
  for n, source in ipairs(item.text) do
    local lines = rows[n]
    -- Keep one real buffer line per row so motions still target the source.
    api.nvim_buf_set_extmark(buf, md.ns, start + n - 1, 0, {
      end_col = #source,
      conceal = "",
      priority = priority,
      virt_text_pos = "overlay",
      virt_text = table.remove(lines, 1),
      virt_lines = lines,
      undo_restore = false,
      invalidate = true,
    })
  end
  -- A buffer opened with wrap already on can reach its first page motion
  -- before CursorMoved or OptionSet records the starting view.
  local previous = vim.w.selfishell_table_view
  if buf == api.nvim_get_current_buf() and (not previous or previous.buf ~= buf) then
    save_view()
  end
  -- Only wrapped tables need post-processing. Markview may draw inline
  -- decorations after this renderer, which can wrap under the overlay.
  table.insert(md.cache, item)
end

local function clear_inline(_, buf, item)
  local start = item.range.row_start
  local stop = start + #item.text
  require("markview.renderers.markdown_inline").clear(buf, start, stop)
  require("markview.renderers.latex").clear(buf, start, stop)
end

local function refresh_preview(buf)
  local state = require("markview.state")
  local actions = require("markview.actions")
  if not state.enabled() or not state.buf_attached(buf) or buf == state.get_splitview_source() then return end
  if buf == api.nvim_get_current_buf() and not actions.in_preview_mode() then return end
  local preview = state.get_buffer_state(buf, false)
  if not preview or not preview.enable then return end
  for _, win in ipairs(vim.fn.win_findbuf(buf)) do
    if vim.wo[win].wrap then
      actions.render(buf)
      if buf == api.nvim_get_current_buf() then follow_cursor() end
      return
    end
  end
end

local pending, timer = {}, nil
local function flush()
  local buffers = pending
  pending, timer = {}, nil
  for buf in pairs(buffers) do
    if api.nvim_buf_is_valid(buf) then refresh_preview(buf) end
  end
end

local function collect(windows)
  for _, win in ipairs(windows) do
    if api.nvim_win_is_valid(win) and vim.wo[win].wrap then
      pending[api.nvim_win_get_buf(win)] = true
    end
  end
end

-- The narrowest view can change when a buffer enters or leaves a split
-- without any change in window dimensions.
local function resize(args)
  if args.event == "WinResized" then
    collect(vim.v.event.windows or api.nvim_tabpage_list_wins(0))
  else
    -- OptionSet can report buffer 0, which win_findbuf does not resolve.
    local buf = args.buf == 0 and api.nvim_get_current_buf() or args.buf
    if not require("markview.state").buf_attached(buf) then return end
    local windows = vim.fn.win_findbuf(buf)
    if (args.event == "BufLeave" or args.event == "WinClosed") and #windows < 2 then return end
    collect(windows)
  end
  if not next(pending) then return end
  if timer then vim.fn.timer_stop(timer) end
  timer = vim.fn.timer_start(60, flush)
end

function M.refresh()
  collect(api.nvim_tabpage_list_wins(0))
  if timer then vim.fn.timer_stop(timer) end
  flush()
end

function M.setup()
  -- Configuration-only updates can leave Neovim 0.12 without CmdAtom.
  if vim.fn.exists("##CmdAtom") == 0 then return end

  local group = api.nvim_create_augroup("SelfishellMarkdownTables", { clear = true })
  api.nvim_create_autocmd("CursorMoved", {
    group = group,
    callback = function() follow_cursor(vim.w.selfishell_table_view) end,
  })
  -- zt and zz move the viewport without firing CursorMoved.
  api.nvim_create_autocmd("WinScrolled", {
    group = group,
    callback = function()
      if vim.b.selfishell_wrapped_tables and vim.wo.wrap then save_view() end
    end,
  })
  -- CmdAtom runs after the viewport settles. G can bypass page overlap,
  -- Ctrl-B can reposition the cursor after CursorMoved, and Ctrl-D at EOF
  -- can leave the cursor stationary with the last row still cut off.
  api.nvim_create_autocmd("CmdAtom", {
    group = group,
    pattern = { "jump", "scroll" },
    callback = function(args)
      local cmd, moved = args.data.cmd, args.data.moved
      local at_end = cmd == "<C-D>" and not moved and vim.fn.line(".") == vim.fn.line("$")
      if cmd == "G" or (cmd == "<C-B>" and moved) or at_end then follow_cursor() end
    end,
  })
  -- Markview renders on OptionSet. Check the new layout once it has finished,
  -- even if the cursor stayed on the same source line.
  api.nvim_create_autocmd("OptionSet", {
    group = group,
    pattern = "wrap",
    callback = function()
      if not vim.wo.wrap then return end
      local win, buf = api.nvim_get_current_win(), api.nvim_get_current_buf()
      vim.schedule(function()
        if win == api.nvim_get_current_win() and buf == api.nvim_get_current_buf() then follow_cursor() end
      end)
    end,
  })
  api.nvim_create_autocmd({ "WinResized", "BufWinEnter", "BufLeave", "WinClosed" }, {
    group = group,
    callback = resize,
  })
  api.nvim_create_autocmd("OptionSet", {
    group = group,
    pattern = { "number", "relativenumber", "numberwidth", "signcolumn", "foldcolumn" },
    callback = resize,
  })
  return { markdown_table = render, __markdown_table = clear_inline }
end

return M
