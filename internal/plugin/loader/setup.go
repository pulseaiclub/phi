package loader

import (
	"errors"

	"github.com/pulseaiclub/lug"

	pluginruntime "github.com/pulseaiclub/phi/internal/plugin/runtime"
	"github.com/pulseaiclub/phi/internal/plugin/schema"
)

// runSetup calls the module's setup(plugin) with the plugin-facing API; each kind
// registry collects whatever the plugin declares under its own runtime.
func runSetup(env *lug.Env, module *lug.Table, runtime *pluginruntime.PluginRuntime, kinds []set) error {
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
	api.Set(lug.String("schema"), lug.TableVal(schema.API(env)))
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
