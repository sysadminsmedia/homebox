package tools

// AllTools returns every MCP tool defined in the server (read and write).
func AllTools(env *Env) []ToolDef {
	var all []ToolDef
	all = append(all, itemTools(env)...)
	all = append(all, attachmentTools(env)...)
	all = append(all, customFieldTools(env)...)
	all = append(all, inventoryTools(env)...)
	all = append(all, bulkTools(env)...)
	all = append(all, identityTools(env)...)
	all = append(all, locationTools(env)...)
	all = append(all, tagTools(env)...)
	all = append(all, entityTypeTools(env)...)
	all = append(all, notifierTools(env)...)
	all = append(all, userTools(env)...)
	all = append(all, groupTools(env)...)
	all = append(all, actionTools(env)...)
	all = append(all, reportingTools(env)...)
	all = append(all, labelTools(env)...)
	all = append(all, miscTools(env)...)
	all = append(all, appHelperTools(env)...)
	return all
}

// ActiveTools returns the tools enabled under the current Readonly and AppsEnabled settings.
func ActiveTools(env *Env) []ToolDef {
	all := AllTools(env)
	out := make([]ToolDef, 0, len(all))
	for _, t := range all {
		if env.Config.Readonly && t.Write {
			continue
		}
		if !env.Config.AppsEnabled && t.UI.IsAppOnly() {
			continue
		}
		out = append(out, t)
	}
	return out
}
