package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/geoberle/harnessy/internal/install"
	"github.com/geoberle/harnessy/internal/native"
	"github.com/geoberle/harnessy/internal/plan"
	"golang.org/x/term"
)

type planPrinter struct {
	strings.Builder
	home    string
	markers map[plan.Kind]string
	drift   []string
}

func (o *CompletedOptions) printPlan(out io.Writer) error {
	p := planPrinter{home: o.Home, markers: map[plan.Kind]string{
		plan.Create: "+", plan.Remove: "-", plan.Update: "~", plan.Adopt: "=", plan.Drop: "drop",
	}}
	if f, ok := out.(*os.File); ok && len(os.Getenv("NO_COLOR")) == 0 && os.Getenv("TERM") != "dumb" && term.IsTerminal(int(f.Fd())) {
		for kind, code := range map[plan.Kind]int{plan.Create: 32, plan.Remove: 31, plan.Update: 33, plan.Adopt: 34} {
			p.markers[kind] = fmt.Sprintf("\x1b[%dm%s\x1b[0m", code, p.markers[kind])
		}
	}
	if len(o.Planned.Harnesses) == 0 {
		_, err := fmt.Fprintln(out, "no harnesses")
		return err
	}
	legend := false
	for _, h := range o.Planned.Harnesses {
		if p.Len() > 0 {
			p.WriteString("\n")
		}
		fmt.Fprintf(&p, "%s · %s\n", printable(h.Name), p.path(h.Dir))
		start := p.Len()
		p.operations(h)
		if p.Len() == start {
			p.WriteString("  no changes\n")
		} else {
			legend = true
		}
		for _, r := range h.Rewritten {
			fmt.Fprintf(&p, "  ! skill %s is a copy with ${CLAUDE_PLUGIN_ROOT} rewritten to %s\n", printable(r.Skill), p.path(r.PluginRoot))
		}
		agents := map[string][]string{}
		for _, d := range h.Dropped {
			for _, field := range d.Fields {
				agents[field] = append(agents[field], d.Agent)
			}
		}
		for _, field := range slices.Sorted(maps.Keys(agents)) {
			fmt.Fprintf(&p, "  ! %s omitted for %s\n", printable(field), printable(strings.Join(agents[field], ", ")))
		}
		if h.T3ManifestMissing {
			fmt.Fprintf(&p, "  ! %s not found: customModels hide no T3 model\n", p.path(filepath.Join(h.T3Dir, plan.T3ModelManifestFile)))
		}
		if warn := install.Warning(h.Harness, o.Home); len(warn) > 0 {
			fmt.Fprintf(&p, "  ! %s\n", printable(warn))
		}
	}
	if legend {
		if _, err := fmt.Fprintf(out, "%s create   %s remove   %s update   %s claim (already matches)   ! warning\n\n", p.markers[plan.Create], p.markers[plan.Remove], p.markers[plan.Update], p.markers[plan.Adopt]); err != nil {
			return err
		}
	}
	_, err := io.WriteString(out, p.String())
	return err
}

func (p *planPrinter) path(path string) string {
	if rel, ok := strings.CutPrefix(path, p.home+string(filepath.Separator)); ok {
		return "~/" + printable(rel)
	}
	return printable(path)
}

func (p *planPrinter) operations(h plan.Harness) {
	if h.CreateDir {
		fmt.Fprintf(p, "  %s dir\n", p.markers[plan.Create])
	}
	path := func(kind plan.Kind, name string) string {
		if (kind == plan.Remove || kind == plan.Drop) && len(h.PreviousDir) > 0 {
			return p.path(filepath.Join(h.PreviousDir, name))
		}
		return printable(name)
	}
	for _, op := range h.Ops {
		target := p.path(op.Link.Target)
		if op.Kind == plan.Update {
			target = p.path(op.Owned) + " → " + target
		}
		fmt.Fprintf(p, "  %s link %s → %s\n", p.markers[op.Kind], path(op.Kind, op.Link.Path), target)
	}
	for _, op := range h.FileOps {
		fmt.Fprintf(p, "  %s file %s\n", p.markers[op.Kind], path(op.Kind, op.Path))
	}
	for _, op := range h.DirOps {
		fmt.Fprintf(p, "  %s dir %s\n", p.markers[op.Kind], path(op.Kind, op.Path))
	}
	for _, pending := range h.Pending {
		fmt.Fprintf(p, "  ! pending fetch %s\n", printable(pending))
	}
	p.nativeEntries(h)
	p.t3Entries(h)
}

func (p *planPrinter) nativeEntries(h plan.Harness) {
	files := map[string][]plan.EntryOp{}
	for _, op := range h.EntryOps {
		file := op.Entry.Path
		if h.EntryDir(op) != h.Dir {
			file = filepath.Join(h.EntryDir(op), file)
		}
		files[file] = append(files[file], op)
	}
	for _, file := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintf(p, "  %s\n", p.path(file))
		for _, op := range files[file] {
			field := entryField(op.Entry)
			if op.Reset {
				p.drift = append(p.drift, field)
			}
			p.entry(op, field, false)
		}
		p.warnDrift()
	}
}

// entryField renders the key and match of a native entry for people to
// read, quoting key parts that hold a dot or a quote.
func entryField(entry plan.EntryRecord) string {
	key := slices.Clone(entry.Key)
	for i, part := range key {
		if strings.ContainsAny(part, ".\"") {
			key[i] = strconv.Quote(part)
		}
	}
	return native.MatchPath(key, entry.Match)
}

func (p *planPrinter) t3Entries(h plan.Harness) {
	providers := map[string][]plan.EntryOp{}
	for _, op := range h.T3EntryOps {
		id := op.Entry.T3ProviderID()
		providers[id] = append(providers[id], op)
	}
	for _, id := range slices.Sorted(maps.Keys(providers)) {
		ops := providers[id]
		fmt.Fprintf(p, "  T3 · %s", p.path(filepath.Join(h.T3Dir, ops[0].Entry.Path)))
		if id != h.Name {
			fmt.Fprintf(p, " · %s", printable(id))
		}
		p.WriteString("\n")
		var claims []string
		var changes []plan.EntryOp
		for _, op := range ops {
			field := op.Entry.Key[len(op.Entry.Key)-1]
			if field == "environment" {
				field = native.MatchPath([]string{field}, op.Entry.Match)
			}
			if op.Reset {
				name := field
				if field == "favorites" {
					name += "[" + modelName(op.Entry.Match["model"]) + "]"
				}
				p.drift = append(p.drift, name)
			}
			switch field {
			case "favorites":
				if op.Kind == plan.Adopt {
					claims = append(claims, op.Entry.Match["model"])
				} else {
					changes = append(changes, op)
				}
				continue
			case "customModels", "hiddenModels":
				var reason func(model string, added bool) string
				if field == "hiddenModels" && len(h.T3ManifestHidden)+len(h.T3ManifestDropped) > 0 {
					reason = func(model string, added bool) string {
						if added && slices.Contains(h.T3ManifestHidden, model) {
							return "  (in T3's model manifest)"
						}
						if !added && slices.Contains(h.T3ManifestDropped, model) {
							return "  (dropped from T3's model manifest)"
						}
						return ""
					}
				}
				if (op.Kind == plan.Update || (op.Kind == plan.Create && reason != nil)) && p.modelDiff(field, op, reason) {
					continue
				}
			}
			p.entry(op, field, true)
		}
		if len(claims) > 0 {
			fmt.Fprintf(p, "  %s favorites  %s\n", p.markers[plan.Adopt], modelList(claims))
		}
		if len(changes) > 0 {
			p.WriteString("    favorites\n")
			for _, kind := range []plan.Kind{plan.Drop, plan.Remove, plan.Update, plan.Create} {
				for _, op := range changes {
					if op.Kind == kind {
						fmt.Fprintf(p, "    %s %s\n", p.markers[kind], modelName(op.Entry.Match["model"]))
					}
				}
			}
		}
		p.warnDrift()
	}
}

func (p *planPrinter) entry(op plan.EntryOp, field string, t3 bool) {
	fmt.Fprintf(p, "  %s %s", p.markers[op.Kind], printable(field))
	if op.Kind != plan.Drop {
		value := op.Current
		if op.Kind == plan.Create {
			value = op.Value
		}
		fmt.Fprintf(p, "  %s", p.value(field, t3, op, value))
		if op.Kind == plan.Update {
			fmt.Fprintf(p, " → %s", p.value(field, t3, op, op.Value))
		}
	}
	p.WriteString("\n")
}

func (p *planPrinter) warnDrift() {
	if len(p.drift) > 0 {
		fmt.Fprintf(p, "  ! changed since the last rollout: %s\n", printable(strings.Join(p.drift, ", ")))
		p.drift = nil
	}
}

// Show membership changes individually. Keep both ordered lists when
// the common models moved, or a duplicate makes membership ambiguous.
// reason, if set, explains why a model is added or removed.
func (p *planPrinter) modelDiff(field string, op plan.EntryOp, reason func(model string, added bool) string) bool {
	var old []string
	if op.Kind != plan.Create {
		var ok bool
		if old, ok = stringList(op.Current); !ok {
			return false
		}
	}
	if reason == nil {
		reason = func(string, bool) string { return "" }
	}
	next := op.Value.([]string)
	var removed, added, retained []string
	for i, m := range old {
		if slices.Contains(old[:i], m) {
			return false
		}
		if slices.Contains(next, m) {
			retained = append(retained, m)
		} else {
			removed = append(removed, m)
		}
	}
	for _, m := range next {
		if !slices.Contains(old, m) {
			added = append(added, m)
		}
	}
	if !slices.Equal(append(retained, added...), next) {
		p.entry(op, field, true)
	} else {
		fmt.Fprintf(p, "    %s\n", field)
	}
	for _, m := range removed {
		fmt.Fprintf(p, "    %s %s%s\n", p.markers[plan.Remove], modelName(m), reason(m, false))
	}
	for _, m := range added {
		fmt.Fprintf(p, "    %s %s%s\n", p.markers[plan.Create], modelName(m), reason(m, true))
	}
	return true
}

func (p *planPrinter) value(field string, t3 bool, op plan.EntryOp, value any) string {
	if !t3 && op.Entry.Setting {
		return settingValue(op.Entry.Key, value)
	}
	if t3 {
		switch field {
		case "enabled":
			if enabled, ok := value.(bool); ok {
				return strconv.FormatBool(enabled)
			}
		case "displayName":
			if s, ok := value.(string); ok {
				return strconv.Quote(s)
			}
		case "driver":
			if s, ok := value.(string); ok {
				return printable(s)
			}
		case "homePath":
			if s, ok := value.(string); ok {
				return p.path(s)
			}
		case "customModels", "hiddenModels":
			if list, ok := stringList(value); ok {
				return modelList(list)
			}
		}
	}
	return "<redacted>"
}

func modelName(name string) string {
	if len(name) == 0 || strings.ContainsAny(name, ",\"\\") || name != strings.TrimSpace(name) {
		return strconv.Quote(name)
	}
	return printable(name)
}

func modelList(list []string) string {
	if len(list) == 0 {
		return "[]"
	}
	names := make([]string, len(list))
	for i, name := range list {
		names[i] = modelName(name)
	}
	return strings.Join(names, ", ")
}

func stringList(v any) ([]string, bool) {
	if list, ok := v.([]string); ok {
		return list, true
	}
	list, ok := v.([]any)
	if !ok {
		return nil, false
	}
	var result []string
	for _, item := range list {
		s, ok := item.(string)
		if !ok {
			return nil, false
		}
		result = append(result, s)
	}
	return result, true
}

// Native settings are open-ended. Only render known keys with their
// expected shape, including when drift or null exposes an old subtree.
func settingValue(key []string, value any) string {
	const hidden = "<redacted>"
	for _, part := range key {
		if strings.Contains(part, ".") {
			return hidden
		}
	}
	switch native.Path(key) {
	case "model", "model_reasoning_effort", "approval_policy", "theme", "share", "sandbox_mode":
		if _, ok := value.(string); !ok {
			return hidden
		}
	case "permissions.allow", "permissions.deny", "permissions.ask":
		rules, ok := stringList(value)
		if !ok {
			return hidden
		}
		// A rule may contain a complete shell command with inline credentials.
		tools := make([]string, len(rules))
		for i, rule := range rules {
			name, _, args := strings.Cut(rule, "(")
			if strings.ContainsAny(name, " =\t\n") {
				return hidden
			}
			tools[i] = name
			if args {
				tools[i] += "(…)"
			}
		}
		value = tools
	case "autoupdate", "features.web_search_request":
		if _, ok := value.(bool); !ok {
			return hidden
		}
	case "tui.scroll_speed":
		switch value.(type) {
		case int, int64, float64, json.Number:
		default:
			return hidden
		}
	default:
		return hidden
	}
	data, err := json.Marshal(value)
	if err != nil {
		return hidden
	}
	return string(data)
}
