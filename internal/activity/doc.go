// Package activity gathers what the live board shows about local AI agents
// (Grok CLI, Claude Code and Codex):
//
//   - task state, from session files and optional lifecycle hooks;
//   - token usage over time, from the agents' local session logs;
//   - rate-limit usage, by calling each provider's usage endpoint with the
//     sign-in the agent already stored on this Mac.
//
// Everything stays on the machine except the usage requests, which go only to
// the provider that issued the credential. Credentials are never logged or
// persisted, and prompt or tool content is never stored.
package activity
