// Package scripting validates and runs Starlark scripts, the operator's and
// those of script steps on the builtin runtime starlark, in-process and under
// limits.
//
// A script defines def main(input): and returns a JSON-safe value. It sees only
// the language's built-ins: no module is registered and load is refused, so a
// script reaches no file, network or clock. Its data arrives as the one
// argument of main.
//
// The engine is a copy of safeg/scripting from SkyG-Org/safety-harness at
// 3f996102c046a31dcad4423afa102020a3a5dd9e, with its modules, funcs and
// allow-lists removed. It may diverge from the source.
//
// Execution is in-process and cannot bound memory, so a script that allocates
// without limit can take looprail's process down with it.
package scripting
