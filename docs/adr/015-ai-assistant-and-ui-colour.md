# ADR 015 — Optional AI assistant; more colourful UI within the approved structure

Status: accepted (product-owner decision, 2026-11-27)

## Context
The planning package lists "AI" as a non-goal (docs/01-PRD.md) and fixes the
UI direction to the Fleetly/Fleety references (ADR-005, AGENTS.md "Do not
change approved UI reference direction"). The product owner explicitly asked
for (1) an in-app AI assistant that can be connected to Claude, OpenAI/Codex or
other providers and (2) a more colourful — but tasteful — component design.

## Decision
* **Assistant** is a separate, optional module (`assistant`), **disabled by
  default**; no cloud dependency is introduced for installations that do not
  enable it (docs/01 "no mandatory cloud" still holds).
  * Providers: `anthropic` through the official Anthropic Go SDK, and `openai`
    for any OpenAI-compatible Chat Completions endpoint (OpenAI incl. Codex
    models, OpenRouter, Gemini's compatible endpoint, self-hosted Ollama/vLLM).
  * The tool-use loop runs inside TrackCore (not a hosted agent service): its
    tools are **read-only** fleet queries executed in-process through the
    native API with the requesting user's principal, so authorization,
    tenant isolation and audit are identical to the UI. No write/command tools.
  * Data sent to the provider is limited to the conversation and tool results;
    the UI states this and administrators choose the providers. Keys are
    secrets (env/file), never stored in the database or returned by the API.
  * Usage is rate-limited per user, bounded in tool iterations, audited, and
    conversations expire (`assistant.retentionDays`).
* **UI colour**: the Fleetly/Fleety structure (warm neutral sidebar, white
  content, orange primary action, map-first fleet view, connection vs motion
  status in text + icon) is kept; components gain a richer, accessible
  semantic palette (tinted badges, coloured status/category accents, clearer
  button hierarchy). The grayscale map remains the default; colourful basemaps
  are user-selectable (see map styles).

## Consequences
The PRD non-goal is superseded for this optional module only. Release notes
and the manual must explain the privacy implications of enabling external AI
providers and recommend a self-hosted model where data must stay on-premise.
