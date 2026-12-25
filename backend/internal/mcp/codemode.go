package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/tools"
)

const (
	codemodeReadToolName  = "codemode_read"
	codemodeWriteToolName = "codemode_write"

	defaultCodemodeTimeoutSeconds = 30
	defaultCodemodeMaxCalls       = 100
	defaultCodemodeMaxLogBytes    = 64 * 1024
	defaultCodemodeMaxResultBytes = 1024 * 1024

	// Charged per log line so empty console.log() calls cannot bypass maxLogBytes.
	codemodeLogEntryOverhead = 16
	// Bounds JS recursion depth inside each goja runtime.
	maxCodemodeCallStack = 256
	// Caps concurrent in-process codemode runtimes to limit peak memory pressure.
	defaultCodemodeMaxConcurrent = 4
)

const maxCodemodeJSONDepth = 64

var (
	errCodemodeTimeout   = errors.New("execution timed out")
	errCodemodeCancel    = errors.New("execution canceled")
	errJSONLimitExceeded = errors.New("JSON size limit exceeded")
	errJSONCycleOrDepth  = errors.New("JSON nesting limit exceeded or cyclic value")

	codemodeSlots = make(chan struct{}, defaultCodemodeMaxConcurrent)
)

type limitedWriter struct {
	buf bytes.Buffer
	max int
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	if w.buf.Len()+len(p) > w.max {
		return 0, errJSONLimitExceeded
	}
	return w.buf.Write(p)
}

func (w *limitedWriter) writeString(s string) error {
	if w.buf.Len()+len(s) > w.max {
		return errJSONLimitExceeded
	}
	_, err := w.buf.WriteString(s)
	return err
}

func (w *limitedWriter) writeByte(b byte) error {
	if w.buf.Len()+1 > w.max {
		return errJSONLimitExceeded
	}
	return w.buf.WriteByte(b)
}

// marshalGojaValueBounded encodes a goja.Value directly to JSON without calling
// Object.Export(), avoiding huge preallocations on sparse arrays (e.g.
// new Array(4294967295)), cycles, and exponential shared-reference DAGs.
func marshalGojaValueBounded(v goja.Value, maxBytes int) ([]byte, error) {
	if maxBytes <= 0 {
		return nil, errJSONLimitExceeded
	}
	w := &limitedWriter{max: maxBytes}
	if err := encodeGojaValueBounded(w, v, 0, map[*goja.Object]bool{}); err != nil {
		return nil, err
	}
	return w.buf.Bytes(), nil
}

func encodeGojaValueBounded(w *limitedWriter, v goja.Value, depth int, active map[*goja.Object]bool) error {
	if depth > maxCodemodeJSONDepth {
		return errJSONCycleOrDepth
	}
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return w.writeString("null")
	}
	if obj, ok := v.(*goja.Object); ok {
		return encodeGojaObjectBounded(w, obj, depth, active)
	}
	return encodeJSONBounded(w, v.Export(), depth)
}

func encodeGojaObjectBounded(w *limitedWriter, obj *goja.Object, depth int, active map[*goja.Object]bool) error {
	if active[obj] {
		return errJSONCycleOrDepth
	}
	active[obj] = true
	defer delete(active, obj)

	if obj.ClassName() == "Array" {
		return encodeGojaArrayBounded(w, obj, depth, active)
	}
	if obj.ClassName() == "Function" {
		return w.writeString("null")
	}

	keys := obj.Keys()
	remaining := w.max - w.buf.Len()
	if len(keys) > remaining/4+1 {
		return errJSONLimitExceeded
	}
	sort.Strings(keys)
	if err := w.writeByte('{'); err != nil {
		return err
	}
	wrote := false
	for _, k := range keys {
		val := obj.Get(k)
		if val == nil || goja.IsUndefined(val) {
			continue
		}
		if o, ok := val.(*goja.Object); ok && o.ClassName() == "Function" {
			continue
		}
		if wrote {
			if err := w.writeByte(','); err != nil {
				return err
			}
		}
		kb, err := json.Marshal(k)
		if err != nil {
			return err
		}
		if _, err := w.Write(kb); err != nil {
			return err
		}
		if err := w.writeByte(':'); err != nil {
			return err
		}
		if err := encodeGojaValueBounded(w, val, depth+1, active); err != nil {
			return err
		}
		wrote = true
	}
	return w.writeByte('}')
}

func encodeGojaArrayBounded(w *limitedWriter, obj *goja.Object, depth int, active map[*goja.Object]bool) error {
	lenVal := obj.Get("length")
	if lenVal == nil || goja.IsUndefined(lenVal) {
		return w.writeString("[]")
	}
	length := lenVal.ToInteger()
	if length < 0 {
		return errJSONLimitExceeded
	}
	// Each element takes at least 1 byte plus a comma separator (except the first),
	// plus 2 bytes for brackets. Reject sparse huge arrays in O(1) before iterating.
	remaining := int64(w.max - w.buf.Len())
	if remaining < 2 || length > remaining/2+1 {
		return errJSONLimitExceeded
	}
	if err := w.writeByte('['); err != nil {
		return err
	}
	for i := int64(0); i < length; i++ {
		if i > 0 {
			if err := w.writeByte(','); err != nil {
				return err
			}
		}
		elem := obj.Get(strconv.FormatInt(i, 10))
		if err := encodeGojaValueBounded(w, elem, depth+1, active); err != nil {
			return err
		}
	}
	return w.writeByte(']')
}

// marshalJSONBounded encodes scalar or already-normalized Go values directly
// to JSON while checking the byte limit and recursion depth.
func marshalJSONBounded(v any, maxBytes int) ([]byte, error) {
	if maxBytes <= 0 {
		return nil, errJSONLimitExceeded
	}
	w := &limitedWriter{max: maxBytes}
	if err := encodeJSONBounded(w, v, 0); err != nil {
		return nil, err
	}
	return w.buf.Bytes(), nil
}

func encodeJSONBounded(w *limitedWriter, v any, depth int) error {
	if depth > maxCodemodeJSONDepth {
		return errJSONCycleOrDepth
	}
	switch x := v.(type) {
	case nil:
		return w.writeString("null")
	case bool:
		if x {
			return w.writeString("true")
		}
		return w.writeString("false")
	case string:
		if len(x)+2 > w.max-w.buf.Len() {
			return errJSONLimitExceeded
		}
		b, err := json.Marshal(x)
		if err != nil {
			return err
		}
		_, err = w.Write(b)
		return err
	case int, int64, int32, uint, uint64, uint32, float64, float32:
		b, err := json.Marshal(x)
		if err != nil {
			return err
		}
		_, err = w.Write(b)
		return err
	case []any:
		if err := w.writeByte('['); err != nil {
			return err
		}
		for i, elem := range x {
			if i > 0 {
				if err := w.writeByte(','); err != nil {
					return err
				}
			}
			if err := encodeJSONBounded(w, elem, depth+1); err != nil {
				return err
			}
		}
		return w.writeByte(']')
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if err := w.writeByte('{'); err != nil {
			return err
		}
		for i, k := range keys {
			if i > 0 {
				if err := w.writeByte(','); err != nil {
					return err
				}
			}
			kb, err := json.Marshal(k)
			if err != nil {
				return err
			}
			if _, err := w.Write(kb); err != nil {
				return err
			}
			if err := w.writeByte(':'); err != nil {
				return err
			}
			if err := encodeJSONBounded(w, x[k], depth+1); err != nil {
				return err
			}
		}
		return w.writeByte('}')
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return err
		}
		_, err = w.Write(b)
		return err
	}
}

type codemodeLimits struct {
	timeout        time.Duration
	maxCalls       int
	maxLogBytes    int
	maxResultBytes int
}

func resolveCodemodeLimits(cfg tools.Config) codemodeLimits {
	timeoutSec := cfg.CodemodeTimeoutSeconds
	if timeoutSec <= 0 {
		timeoutSec = defaultCodemodeTimeoutSeconds
	}
	maxCalls := cfg.CodemodeMaxCalls
	if maxCalls <= 0 {
		maxCalls = defaultCodemodeMaxCalls
	}
	maxLogBytes := cfg.CodemodeMaxLogBytes
	if maxLogBytes <= 0 {
		maxLogBytes = defaultCodemodeMaxLogBytes
	}
	maxResultBytes := cfg.CodemodeMaxResultBytes
	if maxResultBytes <= 0 {
		maxResultBytes = defaultCodemodeMaxResultBytes
	}
	return codemodeLimits{
		timeout:        time.Duration(timeoutSec) * time.Second,
		maxCalls:       maxCalls,
		maxLogBytes:    maxLogBytes,
		maxResultBytes: maxResultBytes,
	}
}

func isCodemodeTool(name string) bool {
	return name == codemodeReadToolName || name == codemodeWriteToolName
}

type codemodeRegistry struct {
	ordered []tools.ToolDef
	byName  map[string]tools.ToolDef
}

// buildCodemodeRegistry constructs the set of MCP tools exposed inside a
// codemode sandbox, automatically including any newly registered active tools
// while excluding codemode tools (no recursion), app-only tools, and (when
// allowWrite is false) write tools.
func buildCodemodeRegistry(activeTools []tools.ToolDef, allowWrite bool) codemodeRegistry {
	reg := codemodeRegistry{
		byName: make(map[string]tools.ToolDef, len(activeTools)),
	}
	for _, t := range activeTools {
		if isCodemodeTool(t.Name) {
			continue
		}
		if t.UI.IsAppOnly() {
			continue
		}
		if !allowWrite && t.Write {
			continue
		}
		if _, dup := reg.byName[t.Name]; dup {
			continue
		}
		reg.byName[t.Name] = t
		reg.ordered = append(reg.ordered, t)
	}
	sort.Slice(reg.ordered, func(i, j int) bool {
		return reg.ordered[i].Name < reg.ordered[j].Name
	})
	return reg
}

func (r codemodeRegistry) names() []string {
	out := make([]string, len(r.ordered))
	for i, t := range r.ordered {
		out[i] = t.Name
	}
	return out
}

// cloneSchema returns a detached deep copy of a tool's InputSchema so scripts
// cannot mutate the live Go map used by schema validation or global caches.
func cloneSchema(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	b, err := json.Marshal(src)
	if err != nil {
		return nil
	}
	var dst map[string]any
	if err := json.Unmarshal(b, &dst); err != nil {
		return nil
	}
	return dst
}

func (r codemodeRegistry) describe(t tools.ToolDef) map[string]any {
	return map[string]any{
		"name":        t.Name,
		"description": t.Description,
		"write":       t.Write,
		"inputSchema": cloneSchema(t.InputSchema),
	}
}

func codemodeDescription(reg codemodeRegistry, allowWrite bool) string {
	var b strings.Builder
	if allowWrite {
		b.WriteString("Execute a sandboxed JavaScript snippet that composes any active Homebox MCP tool (read and write). ")
	} else {
		b.WriteString("Execute a sandboxed JavaScript snippet that composes read-only Homebox MCP tools. Write tools are unavailable. ")
	}
	b.WriteString("Use `return <value>` to return structured JSON output. ")
	b.WriteString("Available globals: `tools.<name>(args?)`, `call(name, args?)`, `listTools(filter?)`, `describeTool(name)`, and `console.log(...)`. ")
	b.WriteString("No filesystem, network, OS, timer, or module access is available.\n\n")
	if names := reg.names(); len(names) > 0 {
		b.WriteString("Accessible tools: ")
		b.WriteString(strings.Join(names, ", "))
		b.WriteString(".")
	} else {
		b.WriteString("Accessible tools: (none).")
	}
	return b.String()
}

func codemodeInputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"code": map[string]any{
				"type":        "string",
				"minLength":   1,
				"description": "JavaScript function body executed in strict mode. Use `return ...` to return a JSON-serializable result.",
			},
		},
		"required": []string{"code"},
	}
}

func boolPtr(v bool) *bool { return &v }

func codemodeAnnotations(write bool) *sdkmcp.ToolAnnotations {
	if write {
		return &sdkmcp.ToolAnnotations{
			Title:           codemodeWriteToolName,
			ReadOnlyHint:    false,
			DestructiveHint: boolPtr(true),
			OpenWorldHint:   boolPtr(false),
		}
	}
	return &sdkmcp.ToolAnnotations{
		Title:           codemodeReadToolName,
		ReadOnlyHint:    true,
		DestructiveHint: boolPtr(false),
		OpenWorldHint:   boolPtr(false),
	}
}

func codemodeTools(env *tools.Env, activeTools []tools.ToolDef) []tools.ToolDef {
	limits := resolveCodemodeLimits(env.Config)

	readReg := buildCodemodeRegistry(activeTools, false)
	out := []tools.ToolDef{
		{
			Name:        codemodeReadToolName,
			Description: codemodeDescription(readReg, false),
			Write:       false,
			InputSchema: codemodeInputSchema(),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				code, _ := args["code"].(string)
				return runCodemode(ctx, readReg, limits, code, false)
			},
		},
	}

	hasWriteTool := false
	for _, tool := range activeTools {
		if tool.Write {
			hasWriteTool = true
			break
		}
	}
	if !env.Config.Readonly && hasWriteTool {
		writeReg := buildCodemodeRegistry(activeTools, true)
		out = append(out, tools.ToolDef{
			Name:        codemodeWriteToolName,
			Description: codemodeDescription(writeReg, true),
			Write:       true,
			InputSchema: codemodeInputSchema(),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				code, _ := args["code"].(string)
				return runCodemode(ctx, writeReg, limits, code, true)
			},
		})
	}

	return out
}

type codemodeLogger struct {
	lines     []string
	usedBytes int
	maxBytes  int
	truncated bool
}

func (l *codemodeLogger) append(level string, args []goja.Value) {
	if l.truncated {
		return
	}
	remaining := l.maxBytes - l.usedBytes - codemodeLogEntryOverhead
	if remaining < 0 {
		l.truncated = true
		l.lines = append(l.lines, "... [log output truncated]")
		return
	}
	var line strings.Builder
	if level != "" {
		prefix := "[" + level + "] "
		if len(prefix) > remaining {
			l.truncated = true
			l.lines = append(l.lines, "... [log output truncated]")
			return
		}
		line.WriteString(prefix)
		remaining -= len(prefix)
	}
	for i, arg := range args {
		if i > 0 {
			if remaining < 1 {
				l.truncated = true
				l.lines = append(l.lines, "... [log output truncated]")
				return
			}
			line.WriteByte(' ')
			remaining--
		}
		s := formatJSLogValue(arg, remaining)
		if len(s) > remaining {
			l.truncated = true
			l.lines = append(l.lines, "... [log output truncated]")
			return
		}
		line.WriteString(s)
		remaining -= len(s)
	}
	l.usedBytes += line.Len() + codemodeLogEntryOverhead
	l.lines = append(l.lines, line.String())
}

// formatJSLogValue formats a JS value directly without calling Object.Export()
// or recursive fmt.Sprint, so sparse arrays, cycles, and DAGs cannot crash or OOM.
func formatJSLogValue(v goja.Value, maxBytes int) string {
	if v == nil || goja.IsUndefined(v) {
		return "undefined"
	}
	if goja.IsNull(v) {
		return "null"
	}
	if _, ok := v.(*goja.Object); ok {
		b, err := marshalGojaValueBounded(v, maxBytes)
		if err == nil {
			return string(b)
		}
		if errors.Is(err, errJSONLimitExceeded) {
			return "[truncated]"
		}
		return "[unserializable]"
	}
	exp := v.Export()
	switch x := exp.(type) {
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case int, int64, int32, uint, uint64, uint32, float64, float32:
		return fmt.Sprint(x)
	default:
		if b, err := marshalJSONBounded(x, maxBytes); err == nil {
			return string(b)
		} else if errors.Is(err, errJSONLimitExceeded) {
			return "[truncated]"
		}
		return "[unserializable]"
	}
}

func invokeToolHandler(ctx context.Context, tool tools.ToolDef, args map[string]any) (res any, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			log.Error().
				Str("tool", tool.Name).
				Interface("panic", rec).
				Bytes("stack", debug.Stack()).
				Msg("MCP tool panicked inside codemode")
			err = fmt.Errorf("internal error while running %s", tool.Name)
		}
	}()
	return tool.Handler(ctx, args)
}

// normalizeToolResult converts a tool handler return value into a plain
// JSON-compatible Go value (lowercase JSON field names) so scripts see the
// exact same shapes as MCP responses.
func normalizeToolResult(result any) (any, error) {
	if result == nil {
		return nil, nil
	}
	switch v := result.(type) {
	case tools.ToolContentResult:
		if v.Value != nil {
			return normalizeToolResult(v.Value)
		}
		if v.TextSummary != "" {
			return v.TextSummary, nil
		}
		return nil, nil
	case *tools.ToolContentResult:
		if v == nil {
			return nil, nil
		}
		return normalizeToolResult(*v)
	case tools.BinaryContent:
		return map[string]any{
			"mimeType":  v.MimeType,
			"uri":       v.URI,
			"sizeBytes": len(v.Data),
		}, nil
	case *tools.BinaryContent:
		if v == nil {
			return nil, nil
		}
		return map[string]any{
			"mimeType":  v.MimeType,
			"uri":       v.URI,
			"sizeBytes": len(v.Data),
		}, nil
	case string, bool, float64, float32, int, int64, int32, uint, uint64, uint32:
		return v, nil
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("failed to serialize tool result: %w", err)
		}
		var out any
		if err := json.Unmarshal(b, &out); err != nil {
			return nil, fmt.Errorf("failed to decode tool result: %w", err)
		}
		return out, nil
	}
}

func bindCodemodeGlobals(vm *goja.Runtime, reg codemodeRegistry, logger *codemodeLogger, invoke func(string, goja.Value) any) error {
	toolsObj := vm.NewObject()
	for _, t := range reg.ordered {
		toolName := t.Name
		if err := toolsObj.Set(toolName, func(c goja.FunctionCall) goja.Value {
			var arg goja.Value
			if len(c.Arguments) > 0 {
				arg = c.Arguments[0]
			}
			return vm.ToValue(invoke(toolName, arg))
		}); err != nil {
			return fmt.Errorf("failed to bind tool %q: %w", toolName, err)
		}
	}
	if err := vm.Set("tools", toolsObj); err != nil {
		return err
	}

	if err := vm.Set("call", func(c goja.FunctionCall) goja.Value {
		if len(c.Arguments) == 0 {
			panic(vm.NewGoError(errors.New("call(name, args?) requires a tool name")))
		}
		name := c.Arguments[0].String()
		var arg goja.Value
		if len(c.Arguments) > 1 {
			arg = c.Arguments[1]
		}
		return vm.ToValue(invoke(name, arg))
	}); err != nil {
		return err
	}

	if err := vm.Set("listTools", func(c goja.FunctionCall) goja.Value {
		filter := ""
		if len(c.Arguments) > 0 && !goja.IsUndefined(c.Arguments[0]) && !goja.IsNull(c.Arguments[0]) {
			filter = strings.ToLower(strings.TrimSpace(c.Arguments[0].String()))
		}
		items := make([]map[string]any, 0, len(reg.ordered))
		for _, t := range reg.ordered {
			if filter != "" &&
				!strings.Contains(strings.ToLower(t.Name), filter) &&
				!strings.Contains(strings.ToLower(t.Description), filter) {
				continue
			}
			items = append(items, reg.describe(t))
		}
		return vm.ToValue(items)
	}); err != nil {
		return err
	}

	if err := vm.Set("describeTool", func(c goja.FunctionCall) goja.Value {
		if len(c.Arguments) == 0 {
			panic(vm.NewGoError(errors.New("describeTool(name) requires a tool name")))
		}
		name := c.Arguments[0].String()
		t, ok := reg.byName[name]
		if !ok {
			panic(vm.NewGoError(fmt.Errorf("tool %q is not available", name)))
		}
		return vm.ToValue(reg.describe(t))
	}); err != nil {
		return err
	}

	consoleObj := vm.NewObject()
	_ = consoleObj.Set("log", func(c goja.FunctionCall) goja.Value {
		logger.append("", c.Arguments)
		return goja.Undefined()
	})
	_ = consoleObj.Set("warn", func(c goja.FunctionCall) goja.Value {
		logger.append("warn", c.Arguments)
		return goja.Undefined()
	})
	_ = consoleObj.Set("error", func(c goja.FunctionCall) goja.Value {
		logger.append("error", c.Arguments)
		return goja.Undefined()
	})
	return vm.Set("console", consoleObj)
}

func startInterruptWatcher(ctx context.Context, vm *goja.Runtime) func() {
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				vm.Interrupt(errCodemodeTimeout)
			} else {
				vm.Interrupt(errCodemodeCancel)
			}
		case <-done:
		}
	}()
	return func() {
		close(done)
		wg.Wait()
	}
}

func safeExceptionString(ctx context.Context, limits codemodeLimits, exc *goja.Exception) (out string) {
	defer func() {
		if rec := recover(); rec != nil {
			switch {
			case errors.Is(ctx.Err(), context.DeadlineExceeded):
				out = fmt.Sprintf("codemode execution timed out after %s", limits.timeout)
			case errors.Is(ctx.Err(), context.Canceled):
				out = "codemode execution canceled"
			default:
				out = "unprintable script exception"
			}
		}
	}()
	return "script error: " + exc.Value().String()
}

func formatCodemodeError(ctx context.Context, limits codemodeLimits, runErr error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("codemode execution timed out after %s", limits.timeout)
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return errors.New("codemode execution canceled")
	}
	var intrErr *goja.InterruptedError
	if errors.As(runErr, &intrErr) {
		return fmt.Errorf("codemode execution interrupted: %v", intrErr.Value())
	}
	var exc *goja.Exception
	if errors.As(runErr, &exc) {
		return errors.New(safeExceptionString(ctx, limits, exc))
	}
	return fmt.Errorf("script error: %w", runErr)
}

// exportCodemodeResult converts a JS return value to a normalized JSON value
// and enforces maxResultBytes without calling Object.Export(). It must be
// called while the interrupt watcher is still active so getters cannot loop
// past the timeout.
func exportCodemodeResult(ctx context.Context, val goja.Value, limits codemodeLimits) (result any, err error) {
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return nil, nil
	}
	var b []byte
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				if e, ok := rec.(error); ok {
					err = formatCodemodeError(ctx, limits, e)
				} else {
					err = formatCodemodeError(ctx, limits, fmt.Errorf("%v", rec))
				}
			}
		}()
		b, err = marshalGojaValueBounded(val, limits.maxResultBytes)
	}()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, fmt.Errorf("codemode execution timed out after %s", limits.timeout)
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return nil, errors.New("codemode execution canceled")
	}
	if errors.Is(err, errJSONLimitExceeded) {
		return nil, fmt.Errorf("script return value exceeds maximum size (%d bytes)", limits.maxResultBytes)
	}
	if err != nil {
		return nil, fmt.Errorf("script return value is not JSON-serializable: %w", err)
	}
	if unmarshalErr := json.Unmarshal(b, &result); unmarshalErr != nil {
		return nil, fmt.Errorf("failed to normalize script return value: %w", unmarshalErr)
	}
	return result, nil
}

func runCodemode(ctx context.Context, reg codemodeRegistry, limits codemodeLimits, code string, allowWrite bool) (any, error) {
	if strings.TrimSpace(code) == "" {
		return nil, errors.New("code is required")
	}

	execCtx, cancel := context.WithTimeout(ctx, limits.timeout)
	defer cancel()

	select {
	case codemodeSlots <- struct{}{}:
		defer func() { <-codemodeSlots }()
	case <-execCtx.Done():
		if errors.Is(execCtx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("codemode execution timed out waiting for worker slot after %s", limits.timeout)
		}
		return nil, errors.New("codemode execution canceled")
	}

	vm := goja.New()
	vm.SetMaxCallStackSize(maxCodemodeCallStack)
	logger := &codemodeLogger{maxBytes: limits.maxLogBytes}
	callCount := 0

	invoke := func(name string, rawArg goja.Value) any {
		if err := execCtx.Err(); err != nil {
			panic(vm.NewGoError(err))
		}
		target, ok := reg.byName[name]
		if !ok {
			if isCodemodeTool(name) {
				panic(vm.NewGoError(fmt.Errorf("tool %q cannot be invoked recursively from codemode", name)))
			}
			if !allowWrite {
				panic(vm.NewGoError(fmt.Errorf("tool %q is not available in %s (unknown or requires write access)", name, codemodeReadToolName)))
			}
			panic(vm.NewGoError(fmt.Errorf("tool %q is not available", name)))
		}
		callCount++
		if callCount > limits.maxCalls {
			panic(vm.NewGoError(fmt.Errorf("exceeded maximum nested tool calls (%d)", limits.maxCalls)))
		}

		rawJSON := json.RawMessage(`{}`)
		if rawArg != nil && !goja.IsUndefined(rawArg) && !goja.IsNull(rawArg) {
			obj, ok := rawArg.(*goja.Object)
			if !ok || obj.ClassName() == "Array" || obj.ClassName() == "Function" {
				panic(vm.NewGoError(fmt.Errorf("arguments for tool %q must be an object", name)))
			}
			b, err := marshalGojaValueBounded(obj, limits.maxResultBytes)
			if err != nil {
				panic(vm.NewGoError(fmt.Errorf("invalid arguments for tool %q: %w", name, err)))
			}
			rawJSON = b
		}

		parsedArgs, err := parseArguments(target, rawJSON)
		if err != nil {
			panic(vm.NewGoError(fmt.Errorf("invalid arguments for tool %q: %w", name, err)))
		}

		res, err := invokeToolHandler(execCtx, target, parsedArgs)
		if err != nil {
			panic(vm.NewGoError(fmt.Errorf("tool %q failed: %w", name, err)))
		}

		normalized, err := normalizeToolResult(res)
		if err != nil {
			panic(vm.NewGoError(fmt.Errorf("tool %q returned unusable result: %w", name, err)))
		}
		return normalized
	}

	if err := bindCodemodeGlobals(vm, reg, logger, invoke); err != nil {
		return nil, err
	}

	stopWatcher := startInterruptWatcher(execCtx, vm)
	defer stopWatcher()

	wrapped := "(function() {\n\"use strict\";\n" + code + "\n})();"
	val, runErr := vm.RunString(wrapped)
	if runErr != nil {
		return nil, formatCodemodeError(execCtx, limits, runErr)
	}

	result, err := exportCodemodeResult(execCtx, val, limits)
	if err != nil {
		return nil, err
	}

	out := map[string]any{
		"result": result,
		"calls":  callCount,
	}
	if len(logger.lines) > 0 {
		out["logs"] = logger.lines
	}
	return out, nil
}
