package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/authoring/agents/internal/params"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// inputs supplies hints for methods this build knows. Only the host catalog
// decides which operations exist. A newer operation can take arbitrary fields.
var inputs = map[string]any{
	agent.MethodHelpGuide:            agent.GuideParams{},
	agent.MethodSessionList:          struct{}{},
	agent.MethodSchemaComponents:     struct{}{},
	agent.MethodSchemaCommands:       struct{}{},
	agent.MethodWorldList:            struct{}{},
	agent.MethodWorldCreate:          agent.CreateWorldParams{},
	agent.MethodWorldDestroy:         agent.WorldParams{},
	agent.MethodWorldRevision:        agent.WorldParams{},
	agent.MethodWorldTree:            agent.TreeParams{},
	agent.MethodWorldDiff:            agent.DiffParams{},
	agent.MethodWorldDiagnostics:     agent.DiagnosticsParams{},
	agent.MethodCmdBatch:             agent.BatchParams{},
	agent.MethodViewportDescribe:     agent.ViewportParams{},
	agent.MethodViewportCapture:      agent.ViewportParams{},
	agent.MethodSimReset:             agent.ResetParams{},
	agent.MethodSimStep:              agent.StepParams{},
	agent.MethodSimRunUntil:          agent.RunUntilParams{},
	agent.MethodSimInjectInput:       agent.InjectParams{},
	agent.MethodSimQuery:             agent.QueryParams{},
	agent.MethodSimSnapshot:          agent.SnapshotParams{},
	agent.MethodSimRestore:           agent.RestoreParams{},
	agent.MethodSimStateHash:         agent.WorldParams{},
	agent.MethodSimFarm:              params.Farm{},
	agent.MethodAssetsList:           agent.AssetListParams{},
	agent.MethodAssetsMove:           agent.AssetMoveParams{},
	agent.MethodAssetsDelete:         agent.AssetDeleteParams{},
	agent.MethodAssetsDuplicate:      agent.DuplicateParams{},
	agent.MethodAssetsReload:         agent.AssetsReloadParams{},
	agent.MethodLogsTail:             agent.LogsParams{},
	agent.MethodDocSave:              agent.DocSaveParams{},
	agent.MethodSceneReload:          agent.SceneReloadParams{},
	agent.MethodWorkspaceFork:        agent.ForkParams{},
	agent.MethodWorkspaceDiff:        agent.WorkspaceParams{},
	agent.MethodWorkspaceMerge:       agent.MergeParams{},
	agent.MethodWorkspaceDiscard:     agent.WorkspaceParams{},
	agent.MethodHistoryUndo:          agent.HistoryUndoParams{},
	agent.MethodHistoryRevertSession: agent.RevertSessionParams{},
	agent.MethodSelectionGet:         agent.SelectionGetParams{},
	agent.MethodSelectionSet:         agent.SelectionSetParams{},
	agent.MethodSelectionTransform:   agent.SelectionTransformParams{},
	agent.MethodTestRun:              params.TestRun{},
	agent.MethodTestSave:             params.TestSave{},
	agent.MethodEntityGet:            agent.EntityGetParams{},
	agent.MethodNavigation:           agent.NavigationParams{},
	agent.MethodEntityFind:           agent.EntityFindParams{},
	agent.MethodPerfStats:            agent.PerfStatsParams{},
	agent.MethodPerfHitch:            agent.PerfHitchParams{},
	agent.MethodJobStatus:            agent.JobParams{},
	agent.MethodJobCancel:            agent.JobParams{},
	agent.MethodAudioListen:          params.AudioListen{},
	agent.MethodAudioClip:            params.AudioClip{},
	agent.MethodFilesChanges:         agent.FilesChangesParams{},
	agent.MethodFilesHistory:         agent.FilesHistoryParams{},
	agent.MethodFilesRead:            agent.FilesReadParams{},
	agent.MethodFilesRestore:         agent.FilesRestoreParams{},
	agent.MethodPlayProfile:          agent.PlayProfileParams{},
	agent.MethodPlayHistory:          struct{}{},
	agent.MethodPlayEdit:             agent.PlayEditParams{},
	agent.MethodPlayLook:             agent.PlayLookParams{},
	agent.MethodPlayDo:               agent.PlayDoParams{},
	agent.MethodPlayMark:             struct{}{},
	agent.MethodPlayBack:             agent.PlayBackParams{},
	agent.MethodPlayTry:              agent.PlayTryParams{},
	agent.MethodPlaySave:             agent.PlaySaveParams{},
	agent.MethodPlayRelease:          struct{}{},
}

// addInputs merges the group's top-level fields and documents which fields
// go with each op. Required fields differ by op, so only op is required
// across the whole group. The engine validates each individual request.
func addInputs(props map[string]any, method string) string {
	t := reflect.TypeOf(inputs[method])
	if t == nil {
		return ""
	}
	var names []string
	for f := range t.Fields() {
		name, options, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "" || name == "-" || name == "op" {
			continue
		}
		if _, exists := props[name]; !exists {
			schema := fieldSchema(f.Type)
			if name == "world" {
				schema["description"] = "edit:<doc>, ws:<id> or pie"
			}
			if method == agent.MethodPlayProfile {
				switch name {
				case "group_by":
					schema["enum"] = []string{"object", "asset", "system", "frame"}
					schema["description"] = "Group by asset for full sizes. Use its ID as an object query to find owners. System and frame read the active scene timeline without starting a sample."
				case "sort":
					schema["description"] = "Sort objects by ram (referenced), blocks (whole Go allocator slots on hosts built with trogonheap), exclusive, shared, growth, gpu, triangles, components or logic. Sort assets by ram, growth, gpu or owners. Growth requires a saved baseline_id. Systems use total, p95, p99, peak or worst. Frames use latest, work, period or alloc. With go_runtime.allocation_tracking, sort systems or sampled objects by allocated for synchronous heap bytes."
				case "baseline_id":
					schema["description"] = "Use capture to replace the shared scene reference or pass the returned ID to compare. Omit sample_ticks and baseline_ram_bytes."
				case "sample_ticks":
					schema["description"] = "Measure graphs and scripts for the next 1–600 normal ticks in shared Play or a standalone game. Poll profile with sort=logic and omit sample_ticks."
				}
			}
			props[name] = schema
		}
		if options == "omitempty" || options == "omitzero" {
			name += "?"
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return ""
	}
	return " (" + strings.Join(names, ", ") + ")"
}

// Keep nested object schemas open. Batch commands have a separate schema
// and predicates can be recursive.
func fieldSchema(t reflect.Type) map[string]any {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == reflect.TypeFor[uuid.UUID]() {
		return map[string]any{"type": "string", "format": "uuid"}
	}
	if t == reflect.TypeFor[json.RawMessage]() {
		return map[string]any{"type": "object"} // inline scenario
	}
	if t == reflect.TypeFor[agent.PlayStep]() || t == reflect.TypeFor[agent.PlayPlan]() || t == reflect.TypeFor[agent.PlayTest]() { // small, and not recursive
		props := map[string]any{}
		for f := range t.Fields() {
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			props[name] = fieldSchema(f.Type)
		}
		if t == reflect.TypeFor[agent.PlayTest]() {
			props["at"] = map[string]any{"type": "string", "description": "JSON pointer into the state, such as /player/x"}
			props["op"] = map[string]any{"type": "string", "enum": []string{"eq", "ne", "lt", "le", "gt", "ge"}}
			props["value"] = map[string]any{}
		}
		return map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	}
	if t == reflect.TypeFor[map[string]float64]() {
		return map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "number"}}
	}
	switch t.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Int, reflect.Int64, reflect.Uint64:
		return map[string]any{"type": "integer"}
	case reflect.Struct, reflect.Map:
		return map[string]any{"type": "object"}
	case reflect.Array, reflect.Slice:
		s := map[string]any{"type": "array", "items": fieldSchema(t.Elem())}
		if t.Kind() == reflect.Array {
			s["minItems"], s["maxItems"] = t.Len(), t.Len()
		}
		return s
	}
	return map[string]any{}
}
