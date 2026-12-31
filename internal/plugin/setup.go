package plugin

import (
	"errors"

	"github.com/pulseaiclub/lug"
)

// bindTemp binds fn under a private global name and returns the function value,
// clearing the global so plugin code can only reach it through the plugin table.
func bindTemp(env *lug.Env, name string, fn func(args ...lug.Value) (lug.Value, error)) lug.Value {
	lug.Bind(env, name, fn)
	value := env.Get(name)
	env.Set(name, lug.Nil)
	return value
}

// runSetup calls the module's setup(plugin) with the plugin-facing API; each kind
// registry collects whatever the plugin declares under its own runtime.
func runSetup(env *lug.Env, module *lug.Table, runtime *PluginRuntime, kinds []set) error {
	setup := module.Get(lug.String("setup"))
	if setup.IsNil() {
		return nil
	}
	if setup.Type() != "function" {
		return errors.New("setup must be a function")
	}
	api := lug.NewTableCap(0, len(kinds)+1)
	for _, kind := range kinds {
		kind.begin()
		name, value := kind.bind(env, runtime)
		api.Set(lug.String(name), value)
	}
	api.Set(lug.String("schema"), lug.TableVal(makeSchemaAPI(env)))
	if _, err := lug.CallErr(env, setup, lug.TableVal(api)); err != nil {
		// A failed setup contributes nothing, not even the declarations that
		// succeeded before the error.
		for _, kind := range kinds {
			kind.rollback()
		}
		return err
	}
	return nil
}
