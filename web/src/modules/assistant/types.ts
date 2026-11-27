/** Assistant API contract (`/api/v1/assistant/*`, ADR-015). */

export interface AssistantProvider {
  id: string
  name: string
  /** `anthropic` | `openai` (OpenAI-compatible) | other */
  type: string
  model: string
}

export interface AssistantInfo {
  enabled: boolean
  providers: AssistantProvider[]
  defaultProvider?: string | null
  /** Provider data-handling notice the user must acknowledge once. */
  dataNotice?: string | null
  maxToolCalls?: number
}

export interface ConversationSummary {
  id: string
  title: string
  providerId?: string | null
  createdAt: string
  updatedAt: string
}

export type ToolStatus = 'started' | 'done' | 'error'

export interface ToolActivity {
  id?: string
  name: string
  summary?: string
  status: ToolStatus
}

export interface ConversationDetail {
  id: string
  title: string
  providerId?: string | null
  messages: { role: 'user' | 'assistant'; text: string; tools?: ToolActivity[]; createdAt: string }[]
}

export interface ChatRequest {
  conversationId?: string
  providerId?: string
  message: string
  language?: 'id' | 'en'
}

export type MessageStatus = 'streaming' | 'done' | 'stopped' | 'error'

export interface ChatError {
  code: string
  message: string
  status?: number
  requestId?: string
}

export interface ChatMessage {
  localId: string
  role: 'user' | 'assistant'
  text: string
  tools: ToolActivity[]
  createdAt: string
  status: MessageStatus
  error?: ChatError
  stopReason?: string
  usage?: { inputTokens: number; outputTokens: number }
}

export const MAX_MESSAGE_LENGTH = 4000
