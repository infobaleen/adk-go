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

package skilltoolset_test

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
	"google.golang.org/adk/tool/functiontool"
	"google.golang.org/adk/tool/skilltoolset"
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
	_, err := skilltoolset.New(skilltoolset.Config{
		Name:   "",
		Skills: []skilltoolset.Skill{{Name: "s1", Tools: []tool.Tool{noopTool(t, "t1")}}},
	})
	if err == nil {
		t.Fatal("expected error for empty toolset name, got nil")
	}
}

func TestNew_ErrorOnNoSkills(t *testing.T) {
	_, err := skilltoolset.New(skilltoolset.Config{Name: "ts"})
	if err == nil {
		t.Fatal("expected error for empty skills, got nil")
	}
}

func TestNew_ErrorOnEmptySkillName(t *testing.T) {
	_, err := skilltoolset.New(skilltoolset.Config{
		Name:   "ts",
		Skills: []skilltoolset.Skill{{Name: "", Tools: []tool.Tool{noopTool(t, "t1")}}},
	})
	if err == nil {
		t.Fatal("expected error for empty skill name, got nil")
	}
}

func TestNew_ErrorOnDuplicateSkillName(t *testing.T) {
	_, err := skilltoolset.New(skilltoolset.Config{
		Name: "ts",
		Skills: []skilltoolset.Skill{
			{Name: "dup", Tools: []tool.Tool{noopTool(t, "t1")}},
			{Name: "dup", Tools: []tool.Tool{noopTool(t, "t2")}},
		},
	})
	if err == nil {
		t.Fatal("expected error for duplicate skill name, got nil")
	}
}

func TestNew_Success(t *testing.T) {
	ts, err := skilltoolset.New(skilltoolset.Config{
		Name: "my_skills",
		Skills: []skilltoolset.Skill{
			{Name: "s1", Description: "skill one", Tools: []tool.Tool{noopTool(t, "t1")}},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ts.Name() != "my_skills" {
		t.Errorf("Name() = %q, want %q", ts.Name(), "my_skills")
	}
}

// --- Tools() visibility tests ---

func TestTools_NoSkillsActive_OnlyActivatorVisible(t *testing.T) {
	ts, err := skilltoolset.New(skilltoolset.Config{
		Name: "ts",
		Skills: []skilltoolset.Skill{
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
	want := []string{"activate_skill"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("tools mismatch (-want +got):\n%s", diff)
	}
}

func TestTools_OneSkillActive_ActivatorPlusSkillTools(t *testing.T) {
	ts, err := skilltoolset.New(skilltoolset.Config{
		Name: "ts",
		Skills: []skilltoolset.Skill{
			{Name: "sql", Description: "SQL tools", Tools: []tool.Tool{noopTool(t, "run_query"), noopTool(t, "explain_plan")}},
			{Name: "code", Description: "code tools", Tools: []tool.Tool{noopTool(t, "lint")}},
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// Pre-activate "sql" skill via session state.
	ctx := makeReadonlyCtx(t, map[string]any{"_skill_sql": true})
	tools, err := ts.Tools(ctx)
	if err != nil {
		t.Fatalf("Tools: %v", err)
	}

	got := toolNames(tools)
	want := []string{"activate_skill", "run_query", "explain_plan"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("tools mismatch (-want +got):\n%s", diff)
	}
}

func TestTools_AllSkillsActive_AllToolsVisible(t *testing.T) {
	ts, err := skilltoolset.New(skilltoolset.Config{
		Name: "ts",
		Skills: []skilltoolset.Skill{
			{Name: "sql", Description: "SQL tools", Tools: []tool.Tool{noopTool(t, "run_query")}},
			{Name: "code", Description: "code tools", Tools: []tool.Tool{noopTool(t, "lint")}},
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	ctx := makeReadonlyCtx(t, map[string]any{"_skill_sql": true, "_skill_code": true})
	tools, err := ts.Tools(ctx)
	if err != nil {
		t.Fatalf("Tools: %v", err)
	}

	got := toolNames(tools)
	want := []string{"activate_skill", "run_query", "lint"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("tools mismatch (-want +got):\n%s", diff)
	}
}

func TestTools_ActivationOrderIsStable(t *testing.T) {
	// Skills should always appear in declaration order, not activation order.
	ts, err := skilltoolset.New(skilltoolset.Config{
		Name: "ts",
		Skills: []skilltoolset.Skill{
			{Name: "a", Tools: []tool.Tool{noopTool(t, "tool_a")}},
			{Name: "b", Tools: []tool.Tool{noopTool(t, "tool_b")}},
			{Name: "c", Tools: []tool.Tool{noopTool(t, "tool_c")}},
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// Activate in reverse order.
	ctx := makeReadonlyCtx(t, map[string]any{"_skill_c": true, "_skill_a": true})
	tools, err := ts.Tools(ctx)
	if err != nil {
		t.Fatalf("Tools: %v", err)
	}

	got := toolNames(tools)
	want := []string{"activate_skill", "tool_a", "tool_c"} // declaration order: a, c
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("tools order mismatch (-want +got):\n%s", diff)
	}
}

// --- Integration test: activate_skill tool runs and expands tools next step ---

func TestSkillActivation_WithMockModel(t *testing.T) {
	sqlTool := noopTool(t, "run_query")

	ts, err := skilltoolset.New(skilltoolset.Config{
		Name: "ts",
		Skills: []skilltoolset.Skill{
			{Name: "sql", Description: "SQL tools", Tools: []tool.Tool{sqlTool}},
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	mockModel := &testutil.MockModel{
		Responses: []*genai.Content{
			// Step 1: agent calls activate_skill("sql").
			{
				Role: genai.RoleModel,
				Parts: []*genai.Part{
					{FunctionCall: &genai.FunctionCall{Name: "activate_skill", Args: map[string]any{"skill": "sql"}}},
				},
			},
			// Step 2: after skill activation, agent calls run_query.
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
		Name:     "skill_agent",
		Model:    mockModel,
		Toolsets: []tool.Toolset{ts},
	})
	if err != nil {
		t.Fatalf("llmagent.New: %v", err)
	}

	runner := testutil.NewTestAgentRunner(t, a)
	events, runErr := testutil.CollectEvents(runner.Run(t, "session1", "use sql skill"))
	if runErr != nil {
		t.Fatalf("Run: %v", runErr)
	}

	// Verify the model saw activate_skill in step 1 and run_query in step 2.
	if len(mockModel.Requests) < 2 {
		t.Fatalf("expected at least 2 LLM requests, got %d", len(mockModel.Requests))
	}

	step1Tools := toolNamesFromRequest(mockModel.Requests[0])
	if diff := cmp.Diff([]string{"activate_skill"}, step1Tools, cmpopts.SortSlices(func(a, b string) bool { return a < b })); diff != "" {
		t.Errorf("step 1 tool mismatch (-want +got):\n%s", diff)
	}

	step2Tools := toolNamesFromRequest(mockModel.Requests[1])
	wantStep2 := []string{"activate_skill", "run_query"}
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
