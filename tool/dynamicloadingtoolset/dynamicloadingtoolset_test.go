// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package dynamicloadingtoolset_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"google.golang.org/genai"

	"google.golang.org/adk/agent"
	"google.golang.org/adk/agent/llmagent"
	icontext "google.golang.org/adk/internal/context"
	"google.golang.org/adk/internal/testutil"
	"google.golang.org/adk/model"
	"google.golang.org/adk/session"
	"google.golang.org/adk/tool"
	"google.golang.org/adk/tool/dynamicloadingtoolset"
	"google.golang.org/adk/tool/functiontool"
)

// makeReadonlyCtx returns a ReadonlyContext backed by an in-memory session
// whose state is pre-populated with initialState.
func makeReadonlyCtx(t *testing.T, initialState map[string]any) agent.ReadonlyContext {
	t.Helper()
	svc := session.InMemoryService()
	resp, err := svc.Create(t.Context(), &session.CreateRequest{
		AppName:   "test_app",
		UserID:    "test_user",
		SessionID: "test_session",
		State:     initialState,
	})
	if err != nil {
		t.Fatalf("failed to create session: %v", err)
	}
	invCtx := icontext.NewInvocationContext(t.Context(), icontext.InvocationContextParams{
		Session: resp.Session,
	})
	return icontext.NewReadonlyContext(invCtx)
}

// noopTool returns a named tool.Tool that does nothing, for use in assertions.
func noopTool(t *testing.T, name string) tool.Tool {
	t.Helper()
	ft, err := functiontool.New(
		functiontool.Config{Name: name, Description: name},
		func(_ tool.Context, _ struct{}) (struct{}, error) { return struct{}{}, nil },
	)
	if err != nil {
		t.Fatalf("failed to create noop tool %q: %v", name, err)
	}
	return ft
}

func toolNames(tools []tool.Tool) []string {
	names := make([]string, len(tools))
	for i, t := range tools {
		names[i] = t.Name()
	}
	return names
}

// --- Construction tests ---

func TestNew_ErrorOnEmptyName(t *testing.T) {
	_, err := dynamicloadingtoolset.New(dynamicloadingtoolset.Config{
		Name:   "",
		Groups: []dynamicloadingtoolset.ToolGroup{{Name: "g1", Tools: []tool.Tool{noopTool(t, "t1")}}},
	})
	if err == nil {
		t.Fatal("expected error for empty toolset name, got nil")
	}
}

func TestNew_ErrorOnNoGroups(t *testing.T) {
	_, err := dynamicloadingtoolset.New(dynamicloadingtoolset.Config{Name: "ts"})
	if err == nil {
		t.Fatal("expected error for empty groups, got nil")
	}
}

func TestNew_ErrorOnEmptyGroupName(t *testing.T) {
	_, err := dynamicloadingtoolset.New(dynamicloadingtoolset.Config{
		Name:   "ts",
		Groups: []dynamicloadingtoolset.ToolGroup{{Name: "", Tools: []tool.Tool{noopTool(t, "t1")}}},
	})
	if err == nil {
		t.Fatal("expected error for empty group name, got nil")
	}
}

func TestNew_ErrorOnDuplicateGroupName(t *testing.T) {
	_, err := dynamicloadingtoolset.New(dynamicloadingtoolset.Config{
		Name: "ts",
		Groups: []dynamicloadingtoolset.ToolGroup{
			{Name: "dup", Tools: []tool.Tool{noopTool(t, "t1")}},
			{Name: "dup", Tools: []tool.Tool{noopTool(t, "t2")}},
		},
	})
	if err == nil {
		t.Fatal("expected error for duplicate group name, got nil")
	}
}

func TestNew_Success(t *testing.T) {
	ts, err := dynamicloadingtoolset.New(dynamicloadingtoolset.Config{
		Name: "my_toolset",
		Groups: []dynamicloadingtoolset.ToolGroup{
			{Name: "g1", Description: "group one", Tools: []tool.Tool{noopTool(t, "t1")}},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ts.Name() != "my_toolset" {
		t.Errorf("Name() = %q, want %q", ts.Name(), "my_toolset")
	}
}

// --- Tools() visibility tests ---

func TestTools_NoGroupsActive_OnlyActivatorVisible(t *testing.T) {
	ts, err := dynamicloadingtoolset.New(dynamicloadingtoolset.Config{
		Name: "ts",
		Groups: []dynamicloadingtoolset.ToolGroup{
			{Name: "sql", Description: "SQL tools", Tools: []tool.Tool{noopTool(t, "run_query")}},
			{Name: "code", Description: "code tools", Tools: []tool.Tool{noopTool(t, "lint")}},
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	ctx := makeReadonlyCtx(t, nil)
	tools, err := ts.Tools(ctx)
	if err != nil {
		t.Fatalf("Tools: %v", err)
	}

	got := toolNames(tools)
	want := []string{"activate_group"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("tools mismatch (-want +got):\n%s", diff)
	}
}

func TestTools_OneGroupActive_ActivatorPlusGroupTools(t *testing.T) {
	ts, err := dynamicloadingtoolset.New(dynamicloadingtoolset.Config{
		Name: "ts",
		Groups: []dynamicloadingtoolset.ToolGroup{
			{Name: "sql", Description: "SQL tools", Tools: []tool.Tool{noopTool(t, "run_query"), noopTool(t, "explain_plan")}},
			{Name: "code", Description: "code tools", Tools: []tool.Tool{noopTool(t, "lint")}},
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// Pre-activate "sql" group via session state.
	ctx := makeReadonlyCtx(t, map[string]any{"_group_sql": true})
	tools, err := ts.Tools(ctx)
	if err != nil {
		t.Fatalf("Tools: %v", err)
	}

	got := toolNames(tools)
	want := []string{"activate_group", "run_query", "explain_plan"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("tools mismatch (-want +got):\n%s", diff)
	}
}

func TestTools_AllGroupsActive_AllToolsVisible(t *testing.T) {
	ts, err := dynamicloadingtoolset.New(dynamicloadingtoolset.Config{
		Name: "ts",
		Groups: []dynamicloadingtoolset.ToolGroup{
			{Name: "sql", Description: "SQL tools", Tools: []tool.Tool{noopTool(t, "run_query")}},
			{Name: "code", Description: "code tools", Tools: []tool.Tool{noopTool(t, "lint")}},
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	ctx := makeReadonlyCtx(t, map[string]any{"_group_sql": true, "_group_code": true})
	tools, err := ts.Tools(ctx)
	if err != nil {
		t.Fatalf("Tools: %v", err)
	}

	got := toolNames(tools)
	want := []string{"activate_group", "run_query", "lint"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("tools mismatch (-want +got):\n%s", diff)
	}
}

func TestTools_ActivationOrderIsStable(t *testing.T) {
	// Groups should always appear in declaration order, not activation order.
	ts, err := dynamicloadingtoolset.New(dynamicloadingtoolset.Config{
		Name: "ts",
		Groups: []dynamicloadingtoolset.ToolGroup{
			{Name: "a", Tools: []tool.Tool{noopTool(t, "tool_a")}},
			{Name: "b", Tools: []tool.Tool{noopTool(t, "tool_b")}},
			{Name: "c", Tools: []tool.Tool{noopTool(t, "tool_c")}},
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// Activate in reverse order.
	ctx := makeReadonlyCtx(t, map[string]any{"_group_c": true, "_group_a": true})
	tools, err := ts.Tools(ctx)
	if err != nil {
		t.Fatalf("Tools: %v", err)
	}

	got := toolNames(tools)
	want := []string{"activate_group", "tool_a", "tool_c"} // declaration order: a, c
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("tools order mismatch (-want +got):\n%s", diff)
	}
}

// --- Integration test: activate_group tool runs and expands tools next step ---

func TestGroupActivation_WithMockModel(t *testing.T) {
	sqlTool := noopTool(t, "run_query")

	ts, err := dynamicloadingtoolset.New(dynamicloadingtoolset.Config{
		Name: "ts",
		Groups: []dynamicloadingtoolset.ToolGroup{
			{Name: "sql", Description: "SQL tools", Tools: []tool.Tool{sqlTool}},
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	mockModel := &testutil.MockModel{
		Responses: []*genai.Content{
			// Step 1: agent calls activate_group("sql").
			{
				Role: genai.RoleModel,
				Parts: []*genai.Part{
					{FunctionCall: &genai.FunctionCall{Name: "activate_group", Args: map[string]any{"group": "sql"}}},
				},
			},
			// Step 2: after group activation, agent calls run_query.
			{
				Role: genai.RoleModel,
				Parts: []*genai.Part{
					{FunctionCall: &genai.FunctionCall{Name: "run_query", Args: map[string]any{}}},
				},
			},
			// Step 3: final text response.
			{
				Role:  genai.RoleModel,
				Parts: []*genai.Part{{Text: "done"}},
			},
		},
	}

	a, err := llmagent.New(llmagent.Config{
		Name:     "dynamic_agent",
		Model:    mockModel,
		Toolsets: []tool.Toolset{ts},
	})
	if err != nil {
		t.Fatalf("llmagent.New: %v", err)
	}

	runner := testutil.NewTestAgentRunner(t, a)
	events, runErr := testutil.CollectEvents(runner.Run(t, "session1", "use sql tools"))
	if runErr != nil {
		t.Fatalf("Run: %v", runErr)
	}

	// Verify the model saw activate_group in step 1 and run_query in step 2.
	if len(mockModel.Requests) < 2 {
		t.Fatalf("expected at least 2 LLM requests, got %d", len(mockModel.Requests))
	}

	step1Tools := toolNamesFromRequest(mockModel.Requests[0])
	if diff := cmp.Diff([]string{"activate_group"}, step1Tools, cmpopts.SortSlices(func(a, b string) bool { return a < b })); diff != "" {
		t.Errorf("step 1 tool mismatch (-want +got):\n%s", diff)
	}

	step2Tools := toolNamesFromRequest(mockModel.Requests[1])
	wantStep2 := []string{"activate_group", "run_query"}
	if diff := cmp.Diff(wantStep2, step2Tools, cmpopts.SortSlices(func(a, b string) bool { return a < b })); diff != "" {
		t.Errorf("step 2 tool mismatch (-want +got):\n%s", diff)
	}

	_ = events
}

// toolNamesFromRequest extracts function declaration names from an LLM request.
func toolNamesFromRequest(req *model.LLMRequest) []string {
	if req.Config == nil {
		return nil
	}
	var names []string
	for _, t := range req.Config.Tools {
		if t == nil {
			continue
		}
		for _, decl := range t.FunctionDeclarations {
			if decl != nil {
				names = append(names, decl.Name)
			}
		}
	}
	return names
}
