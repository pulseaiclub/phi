-- The host is a runtime value. This local contract gives lug's checker the
-- shape of the host API and keeps the callback input strongly typed.
type SchemaOpts = {
    optional: boolean,
}

type Schema = {
    string: (string?, SchemaOpts?) -> any,
    integer: (string?, SchemaOpts?) -> any,
    number: (string?, SchemaOpts?) -> any,
    boolean: (string?, SchemaOpts?) -> any,
    enum: ({ any }, string?, SchemaOpts?) -> any,
    array: (any, string?, SchemaOpts?) -> any,
    object: ({ [string]: any }, string?, SchemaOpts?) -> any,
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
        input = {
            name = host.schema.string("Person name."),
            punctuation = host.schema.enum({"!", ".", "?"}, "Ending punctuation.", {optional = true}),
        },
        run = function(input: Input): string
            -- Assign a default instead of returning early: the type checker
            -- narrows on assignment, not on early-return guards.
            local punctuation = input.punctuation
            if punctuation == nil then
                punctuation = "!"
            end
            return "Hello, " .. input.name .. punctuation
        end,
    }
end

return M
