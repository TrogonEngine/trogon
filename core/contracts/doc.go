// Package contracts is Tier 1 of the engine's dependency DAG: interfaces,
// handle types, value components, events, commands and schemas shared by
// plugins that must never import each other.
//
// Packages under contracts/ import only the standard library, core/ and
// github.com/go-gl/mathgl. A plugin can require a capability defined here
// without depending on the module that provides it.
package contracts
