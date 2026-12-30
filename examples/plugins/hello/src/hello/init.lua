-- The host is a runtime value. This local contract gives lug's checker the
-- shape of the host API and keeps the callback input strongly typed.
type Schema = {
    string: (string) -> any,
    integer: (string) -> any,
    number: (string) -> any,
    boolean: (string) -> any,
    enum: ({ string }, string) -> any,
    array: (any, string) -> any,
    object: ({ [string]: any }, string?) -> any,
    optional: (any) -> any,
}

type Input = {
    name: string,
    punctuation: ("!" | "." | "?")?,
}

type Tool = {
    name: string,
    description: string,
    input: any,
    run: (Input) -> string,
}

type Host = {
    tool: (Tool) -> (),
    schema: Schema,
}

local M = {
    id = "hello",
    api = 1,
    version = "0.1.0",
}

function M.setup(host: Host)
    host.tool {
        name = "hello",
        description = "Return a greeting for a person.",
        input = host.schema.object {
            name = host.schema.string("Person name."),
            punctuation = host.schema.optional(
                host.schema.enum({"!", ".", "?"}, "Ending punctuation.")
            ),
        },
        run = function(input: Input): string
            local punctuation = input.punctuation
            if punctuation == nil then
                return "Hello, " .. input.name .. "!"
            end
            return "Hello, " .. input.name .. punctuation
        end,
    }
end

return M
