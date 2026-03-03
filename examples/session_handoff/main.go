// Copyright 2025 Google LLC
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

// Package main demonstrates how to share a session between two different agents.
package main

import (
	"context"
	"fmt"
	"log"

	"google.golang.org/genai"

	"google.golang.org/adk/agent"
	"google.golang.org/adk/agent/llmagent"
	"google.golang.org/adk/model"
	"google.golang.org/adk/model/gemini"
	"google.golang.org/adk/runner"
	"google.golang.org/adk/session"
)

func main() {
	ctx := context.Background()

	// 1. Setup Dependencies
	// Use In-Memory session service for this example.
	sessionService := session.InMemoryService()

	// Initialize the model.
	// You can also use gemini.NewModel with APIKey if preferred, similar to quickstart.
	var llm model.LLM
	var err error
	llm, err = gemini.NewModel(ctx, "gemini-2.5-flash", nil)

	if err != nil {
		log.Fatalf("Failed to create model: %v", err)
	}

	// 2. Define Agent A (Chat Agent)
	chatAgent, err := llmagent.New(llmagent.Config{
		Name:        "chat_agent",
		Model:       llm,
		Description: "A helpful chat assistant.",
		Instruction: "You are a helpful assistant. Keep your responses concise.",
	})
	if err != nil {
		log.Fatalf("Failed to create chat agent: %v", err)
	}

	// 3. Define Agent B (Title Agent)
	titleAgent, err := llmagent.New(llmagent.Config{
		Name:  "title_agent",
		Model: llm,
		// This agent is designed to just look at history and summarize/title it.
		Description: "Generates titles for conversations.",
		Instruction: `You are a title generator. 
		Your task is to read the conversation history and generate a short, relevant title (max 5 words).
		Do NOT convert this into a chat. Just output the title. Prefix with "Title: "`,
	})
	if err != nil {
		log.Fatalf("Failed to create title agent: %v", err)
	}

	// 4. Simulate Conversation (Agent A)
	sessionID := "shared-session-example"
	userID := "user-123"
	appName := "chat-agent"

	// Create a runner for the Chat Agent.
	chatRunner, err := runner.New(runner.Config{
		AppName:        appName,
		Agent:          chatAgent,
		SessionService: sessionService,
	})
	if err != nil {
		log.Fatalf("Failed to create chat runner: %v", err)
	}

	// Create the session explicitly
	_, err = sessionService.Create(ctx, &session.CreateRequest{
		AppName:   appName,
		UserID:    userID,
		SessionID: sessionID,
	})
	if err != nil {
		log.Fatalf("Failed to create session: %v", err)
	}

	// Helper to run a turn
	runTurn := func(r *runner.Runner, input string) {
		fmt.Printf("\n--- User: %s ---\n", input)
		userMsg := &genai.Content{
			Role:  "user",
			Parts: []*genai.Part{{Text: input}},
		}

		// Passing empty config for simplicity
		for event, err := range r.Run(ctx, userID, sessionID, userMsg, agent.RunConfig{}) {
			if err != nil {
				log.Printf("Error during run: %v", err)
				continue
			}
			if event.LLMResponse.Content != nil {
				for _, part := range event.LLMResponse.Content.Parts {
					if part.Text != "" {
						fmt.Printf("Agent (%s): %s\n", event.Author, part.Text)
					}
				}
			}
		}
	}

	// Chat with Agent A
	runTurn(chatRunner, "Hello! I want to talk about planets.")
	runTurn(chatRunner, "What is the largest planet in our solar system?")
	runTurn(chatRunner, "And which one is closest to the sun?")

	// 5. Perform Handoff (Agent B)
	fmt.Println("\n\n=== Switching to Title Agent ===")

	// Create a READ-ONLY wrapper for the session service.
	readOnlyService := &readOnlySessionService{
		Service: sessionService,
	}
	// Create a runner for the Title Agent using the read-only service.
	titleRunner, err := runner.New(runner.Config{
		AppName:        appName,    // this should be the same as chatRunner (important!)
		Agent:          titleAgent, // This is the side-agent which loads the session using the AppName hijacking
		SessionService: readOnlyService,
	})
	if err != nil {
		log.Fatalf("Failed to create title runner: %v", err)
	}

	// Trigger the title agent.
	runTurn(titleRunner, "Generate a title for this conversation.")
	runTurn(chatRunner, "What is the title of the current session?") // Uses the same sessionId and appName but with a readOnlySessionService to avoid modifying the main line session state.
}

type readOnlySessionService struct {
	session.Service
}

func (s *readOnlySessionService) Create(ctx context.Context, req *session.CreateRequest) (*session.CreateResponse, error) {
	return s.Service.Create(ctx, req)
}

func (s *readOnlySessionService) AppendEvent(ctx context.Context, sess session.Session, event *session.Event) error {
	return nil
}
