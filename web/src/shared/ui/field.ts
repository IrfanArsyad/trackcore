import { computed, inject, type ComputedRef, type InjectionKey } from 'vue'

export interface FieldContext {
  id: string
  describedBy: ComputedRef<string | undefined>
  invalid: ComputedRef<boolean>
  required: ComputedRef<boolean>
}

export const FIELD_CTX: InjectionKey<FieldContext> = Symbol('tc-field')

/** Accessibility attributes for a control rendered inside <FormField>. */
export function useFieldAttrs(ownId?: () => string | undefined) {
  const ctx = inject(FIELD_CTX, null)
  return computed(() => ({
    id: ownId?.() ?? ctx?.id,
    'aria-describedby': ctx?.describedBy.value,
    'aria-invalid': ctx?.invalid.value ? 'true' : undefined,
    'aria-required': ctx?.required.value ? 'true' : undefined,
  }))
}
