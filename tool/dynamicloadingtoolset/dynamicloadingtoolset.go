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

// Package dynamicloadingtoolset provides a Toolset that conditionally exposes
// tools based on group activation. Groups are additive: once activated within
// a session they remain active and cannot be deactivated.
//
// Initially only an "activate_group" meta-tool is visible to the agent.
// When the agent calls activate_group, the group's tools are appended to the
// available tool set for all subsequent steps in the session.
//
// For within-invocation activation (i.e. the new tools become visible within
// the same user message), the Flow must reset its tool cache between steps.
// See [google.golang.org/adk/internal/llminternal.Flow].
package dynamicloadingtoolset

import (
	"errors"
	"fmt"
	"strings"

	"google.golang.org/adk/agent"
	"google.golang.org/adk/session"
	"google.golang.org/adk/tool"
	"google.golang.org/adk/tool/functiontool"
)

// stateKeyPrefix is the session-state key prefix used to record activated groups.
// Keys take the form "_group_<name>".
const stateKeyPrefix = "_group_"

// ToolGroup is a named group of tools that can be unlocked by the agent at runtime.
type ToolGroup struct {
	// Name is the unique identifier used when calling activate_group.
	Name string
	// Description is shown to the agent in the activate_group tool description
	// so it can decide which group to activate.
	Description string
	// Instructions are returned to the agent as the result of activate_group,
	// providing guidance on how to use the newly unlocked tools.
	Instructions string
	// Tools are exposed to the agent once this group is activated.
	Tools []tool.Tool
}

// Config holds the configuration for a DynamicLoadingToolset.
type Config struct {
	// Name identifies this toolset.
	Name string
	// Groups is the list of tool groups managed by this toolset.
	// Each group name must be non-empty and unique within the toolset.
	Groups []ToolGroup
}

// DynamicLoadingToolset is a [tool.Toolset] that exposes tools conditionally
// based on which groups have been activated in the current session.
//
// Use [New] to construct a DynamicLoadingToolset.
type DynamicLoadingToolset struct {
	name      string
	groups    []ToolGroup
	groupSet  map[string]bool // set of valid group names for O(1) lookup
	activator tool.Tool
}

func (d *DynamicLoadingToolset) groupStateKey(groupName string) string {
	return stateKeyPrefix + groupName
}

// activateGroupArgs are the arguments for the built-in activate_group tool.
type activateGroupArgs struct {
	// Group is the name of the group to activate.
	Group string `json:"group"`
}

// activateGroupResult is the result returned by the activate_group tool.
type activateGroupResult struct {
	Instructions string `json:"instructions"`
}

// New creates a DynamicLoadingToolset from the provided Config.
// It returns an error if the config is invalid (empty name, no groups,
// duplicate group names, or groups with empty names).
func New(cfg Config) (*DynamicLoadingToolset, error) {
	if cfg.Name == "" {
		return nil, errors.New("dynamicloadingtoolset: Name must not be empty")
	}
	if len(cfg.Groups) == 0 {
		return nil, errors.New("dynamicloadingtoolset: Groups must not be empty")
	}

	groupSet := make(map[string]bool, len(cfg.Groups))
	for _, g := range cfg.Groups {
		if g.Name == "" {
			return nil, errors.New("dynamicloadingtoolset: each ToolGroup must have a non-empty Name")
		}
		if groupSet[g.Name] {
			return nil, fmt.Errorf("dynamicloadingtoolset: duplicate group name %q", g.Name)
		}
		groupSet[g.Name] = true
	}

	descs := make([]string, len(cfg.Groups))
	for i, g := range cfg.Groups {
		descs[i] = g.Name + ": " + g.Description
	}

	dt := &DynamicLoadingToolset{
		name:     cfg.Name,
		groups:   cfg.Groups,
		groupSet: groupSet,
	}

	activator, err := functiontool.New(
		functiontool.Config{
			Name:        "activate_group",
			Description: "Activate a tool group to unlock additional tools. Available groups — " + strings.Join(descs, "; "),
		},
		func(ctx tool.Context, args activateGroupArgs) (activateGroupResult, error) {
			if !groupSet[args.Group] {
				return activateGroupResult{}, fmt.Errorf("unknown group %q; available: %s", args.Group, strings.Join(descs, ", "))
			}
			if err := ctx.State().Set(dt.groupStateKey(args.Group), true); err != nil {
				return activateGroupResult{}, fmt.Errorf("failed to activate group %q: %w", args.Group, err)
			}
			for _, g := range cfg.Groups {
				if g.Name == args.Group {
					return activateGroupResult{Instructions: fmt.Sprintf("Group %q activated.\n\n%s", args.Group, g.Instructions)}, nil
				}
			}
			return activateGroupResult{}, fmt.Errorf("failed to find group %q", args.Group)
		},
	)
	if err != nil {
		return nil, fmt.Errorf("dynamicloadingtoolset: failed to create activator tool: %w", err)
	}

	dt.activator = activator
	return dt, nil
}

// Name implements [tool.Toolset].
func (d *DynamicLoadingToolset) Name() string { return d.name }

// Tools implements [tool.Toolset]. It always includes the activate_group
// meta-tool, and appends the tools of each group that has been activated in
// the current session.
func (d *DynamicLoadingToolset) Tools(ctx agent.ReadonlyContext) ([]tool.Tool, error) {
	result := []tool.Tool{d.activator}
	for _, g := range d.groups {
		_, err := ctx.ReadonlyState().Get(d.groupStateKey(g.Name))
		if errors.Is(err, session.ErrStateKeyNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("dynamicloadingtoolset: failed to read activation state for group %q: %w", g.Name, err)
		}
		result = append(result, g.Tools...)
	}
	return result, nil
}
