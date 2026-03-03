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

// Package skilltoolset provides a Toolset that conditionally exposes tools
// based on skill activation. Skills are additive: once activated within a
// session they remain active and cannot be deactivated.
//
// Initially only an "activate_skill" meta-tool is visible to the agent.
// When the agent calls activate_skill, the skill's tools are appended to the
// available tool set for all subsequent steps in the session.
//
// For within-invocation activation (i.e. the new tools become visible within
// the same user message), the Flow must reset its tool cache between steps.
// See [google.golang.org/adk/internal/llminternal.Flow].
package skilltoolset

import (
	"errors"
	"fmt"
	"strings"

	"google.golang.org/adk/agent"
	"google.golang.org/adk/session"
	"google.golang.org/adk/tool"
	"google.golang.org/adk/tool/functiontool"
)

// stateKeyPrefix is the session-state key prefix used to record activated skills.
// Keys take the form "_skill_<name>".
const stateKeyPrefix = "_skill_"

// Skill is a named group of tools that can be unlocked by the agent at runtime.
type Skill struct {
	// Name is the unique identifier used when calling activate_skill.
	Name string
	// Description is shown to the agent in the activate_skill tool description
	// so it can decide which skill to activate.
	Description string
	// Tools are exposed to the agent once this skill is activated.
	Tools []tool.Tool
}

// Config holds the configuration for a SkillToolset.
type Config struct {
	// Name identifies this toolset.
	Name string
	// Skills is the list of skills managed by this toolset.
	// Each skill name must be non-empty and unique within the toolset.
	Skills []Skill
}

// SkillToolset is a [tool.Toolset] that exposes tools conditionally based on
// which skills have been activated in the current session.
//
// Use [New] to construct a SkillToolset.
type SkillToolset struct {
	name      string
	skills    []Skill
	skillSet  map[string]bool // set of valid skill names for O(1) lookup
	activator tool.Tool
}

func (s *SkillToolset) toolStateKey(skillName string) string {
	return stateKeyPrefix + skillName
}

// activateSkillArgs are the arguments for the built-in activate_skill tool.
type activateSkillArgs struct {
	// Skill is the name of the skill to activate.
	Skill string `json:"skill"`
}

// activateSkillResult is the result returned by the activate_skill tool.
type activateSkillResult struct {
	Result string `json:"result"`
}

// New creates a SkillToolset from the provided Config.
// It returns an error if the config is invalid (empty name, no skills,
// duplicate skill names, or skills with empty names).
func New(cfg Config) (*SkillToolset, error) {
	if cfg.Name == "" {
		return nil, errors.New("skilltoolset: Name must not be empty")
	}
	if len(cfg.Skills) == 0 {
		return nil, errors.New("skilltoolset: Skills must not be empty")
	}

	skillSet := make(map[string]bool, len(cfg.Skills))
	for _, s := range cfg.Skills {
		if s.Name == "" {
			return nil, errors.New("skilltoolset: each Skill must have a non-empty Name")
		}
		if skillSet[s.Name] {
			return nil, fmt.Errorf("skilltoolset: duplicate skill name %q", s.Name)
		}
		skillSet[s.Name] = true
	}

	descs := make([]string, len(cfg.Skills))
	for i, s := range cfg.Skills {
		descs[i] = s.Name + ": " + s.Description
	}

	st := &SkillToolset{
		name:     cfg.Name,
		skills:   cfg.Skills,
		skillSet: skillSet,
	}

	activator, err := functiontool.New(
		functiontool.Config{
			Name:        "activate_skill",
			Description: "Activate a skill to unlock additional tools. Available skills — " + strings.Join(descs, "; "),
		},
		func(ctx tool.Context, args activateSkillArgs) (activateSkillResult, error) {
			if !skillSet[args.Skill] {
				return activateSkillResult{}, fmt.Errorf("unknown skill %q; available: %s", args.Skill, strings.Join(descs, ", "))
			}
			if err := ctx.State().Set(st.toolStateKey(args.Skill), true); err != nil {
				return activateSkillResult{}, fmt.Errorf("failed to activate skill %q: %w", args.Skill, err)
			}
			return activateSkillResult{Result: fmt.Sprintf("Skill %q activated.", args.Skill)}, nil
		},
	)
	if err != nil {
		return nil, fmt.Errorf("skilltoolset: failed to create activator tool: %w", err)
	}

	st.activator = activator
	return st, nil
}

// Name implements [tool.Toolset].
func (s *SkillToolset) Name() string { return s.name }

// Tools implements [tool.Toolset]. It always includes the activate_skill
// meta-tool, and appends the tools of each skill that has been activated in
// the current session.
func (s *SkillToolset) Tools(ctx agent.ReadonlyContext) ([]tool.Tool, error) {
	result := []tool.Tool{s.activator}
	for _, sk := range s.skills {
		_, err := ctx.ReadonlyState().Get(s.toolStateKey(sk.Name))
		if errors.Is(err, session.ErrStateKeyNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("skilltoolset: failed to read activation state for skill %q: %w", sk.Name, err)
		}
		result = append(result, sk.Tools...)
	}
	return result, nil
}
