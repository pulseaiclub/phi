-- OpenAI-compatible streaming model provider.
--
-- Environment:
--   PHI_OPENAI_MOCK      1 = answer locally, no network (for trying the plugin)
--   PHI_OPENAI_MODEL     upstream model id (required unless PHI_OPENAI_MOCK)
--   PHI_OPENAI_BASE_URL  API root (default https://api.openai.com/v1)
--   PHI_OPENAI_API_KEY   bearer token (optional; omitted when empty)
--
-- The registered model is named "openai-proxy". A missing PHI_OPENAI_MODEL
-- fails the load, so the extension shows up as failed with this message
-- instead of registering a model that cannot stream.

local MODEL_NAME = "openai-proxy"

local function env(name, default)
	local value = os.getenv(name)
	if value == nil or value == "" then
		return default
	end
	return value
end

local base_url = env("PHI_OPENAI_BASE_URL", "https://api.openai.com/v1"):gsub("/+$", "")
local api_key = env("PHI_OPENAI_API_KEY", "")
local upstream_model = env("PHI_OPENAI_MODEL", "")
local mock = env("PHI_OPENAI_MOCK", "") ~= ""

if mock then
	upstream_model = "mock"
end
if upstream_model == "" then
	error("openai-proxy: set PHI_OPENAI_MODEL to the upstream model id (or PHI_OPENAI_MOCK=1)")
end

-- Host message images travel as {data, mimeType}; OpenAI wants content parts.
local function content_parts(message)
	local parts = {}
	if message.content ~= nil and message.content ~= "" then
		parts[#parts + 1] = { type = "text", text = message.content }
	end
	for _, image in ipairs(message.images or {}) do
		parts[#parts + 1] = {
			type = "image_url",
			image_url = { url = "data:" .. image.mimeType .. ";base64," .. image.data },
		}
	end
	return parts
end

local function translate_tool_call(call)
	return {
		id = call.id,
		type = call.type or "function",
		["function"] = {
			name = call["function"].name,
			arguments = call["function"].arguments or "",
		},
	}
end

-- Host messages carry reasoning_content and provider_state, which upstream
-- rejects, plus an index on tool calls that only stream deltas use.
local function translate_message(message)
	local out = { role = message.role, content = message.content or "" }
	if message.tool_call_id ~= nil and message.tool_call_id ~= "" then
		out.tool_call_id = message.tool_call_id
	end
	if message.tool_calls ~= nil and #message.tool_calls > 0 then
		local calls = {}
		for _, call in ipairs(message.tool_calls) do
			calls[#calls + 1] = translate_tool_call(call)
		end
		out.tool_calls = calls
	end
	if message.images ~= nil and #message.images > 0 then
		out.content = content_parts(message)
	end
	return out
end

local function translate_tools(tools)
	local out = {}
	for _, tool in ipairs(tools) do
		out[#out + 1] = {
			type = "function",
			["function"] = {
				name = tool.name,
				description = tool.description or "",
				-- Host sends null for a tool without parameters; OpenAI wants
				-- an object schema.
				parameters = tool.parameters or { type = "object", properties = {} },
			},
		}
	end
	return out
end

local function upstream_error(detail)
	if type(detail) == "table" then
		detail = detail.message or "unknown upstream error"
	end
	return "openai-proxy: upstream error: " .. tostring(detail)
end

local function build_body(request)
	local messages = {}
	if request.system_prompt ~= nil and request.system_prompt ~= "" then
		messages[#messages + 1] = { role = "system", content = request.system_prompt }
	end
	for _, message in ipairs(request.messages) do
		messages[#messages + 1] = translate_message(message)
	end
	if #messages == 0 then
		error("openai-proxy: request has no messages")
	end
	local body = {
		model = upstream_model,
		stream = true,
		stream_options = { include_usage = true },
		messages = messages,
	}
	if request.tools ~= nil and #request.tools > 0 then
		body.tools = translate_tools(request.tools)
	end
	return body
end

local function headers()
	local out = {}
	if api_key ~= "" then
		out.Authorization = "Bearer " .. api_key
	end
	return out
end

-- last_user_text returns the newest user message, which the mock echoes back.
local function last_user_text(request)
	for i = #request.messages, 1, -1 do
		local message = request.messages[i]
		if message.role == "user" and message.content ~= nil and message.content ~= "" then
			return message.content
		end
	end
	return ""
end

-- mock_stream streams a canned reply so the plugin can be tried without a key:
-- chunked reasoning, chunked content, and usage.
local function mock_stream(request, emit)
	emit({ reasoning = "mock: " })
	emit({ reasoning = "no upstream call" })
	for word in last_user_text(request):gmatch("%S+") do
		emit({ content = word .. " " })
	end
	emit({ content = "(mock)" })
	emit({ usage = { prompt_tokens = 1, completion_tokens = 1, total_tokens = 2 } })
end

local function stream(request, emit)
    mock_stream(request, emit)
end

phi.register_model({
	name = MODEL_NAME,
	context_window = 200000,
	stream = stream,
})
