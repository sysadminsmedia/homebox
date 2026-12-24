package tools

// AllTools returns every MCP tool defined in the server (read and write).
func AllTools(env *Env) []ToolDef {
	var all []ToolDef
	all = append(all, itemTools(env)...)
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
	return all
}

// ActiveTools returns the tools enabled under the current Readonly setting.
func ActiveTools(env *Env) []ToolDef {
	all := AllTools(env)
	if !env.Config.Readonly {
		return all
	}
	out := make([]ToolDef, 0, len(all))
	for _, t := range all {
		if !t.Write {
			out = append(out, t)
		}
	}
	return out
}
