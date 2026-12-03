<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import AssignOwnersDialog from '@/shared/crud/AssignOwnersDialog.vue'
import { useAssign } from '@/shared/crud/useAssign'
import type { ComputedAttribute } from '@/shared/api/types'
import { useSession } from '@/shared/session/session'
import ResourcePage from '@/shared/crud/ResourcePage.vue'
import type { FieldDef, FormModel } from '@/shared/crud/types'
import type { Column } from '@/shared/ui/types'
import ExpressionTools from '../components/ExpressionTools.vue'

/** Computed attributes (TC-12): CEL expressions with test and JEXL conversion. */
const { t } = useI18n()
const { assignTarget, assignOpen, assignReadonly, assignAction } = useAssign()
const session = useSession()
const canWrite = computed(() => session.can('write'))

const typeOptions = computed(() => (['number', 'boolean', 'string'] as const).map((v) => ({ value: v, label: t(`attributes.types.${v}`) })))

const columns = computed<Column<ComputedAttribute>[]>(() => [
  { key: 'description', label: t('attributes.description'), sortable: true },
  { key: 'attribute', label: t('attributes.attribute'), sortable: true },
  { key: 'expression', label: t('attributes.expression'), hideOnMobile: true },
  { key: 'type', label: t('attributes.type'), format: (r) => t(`attributes.types.${r.type}`) },
  { key: 'priority', label: t('attributes.priority'), align: 'right', hideOnMobile: true },
])

const fields = computed<FieldDef[]>(() => [
  { key: 'description', label: t('attributes.description'), type: 'text', required: true },
  { key: 'attribute', label: t('attributes.attribute'), type: 'text', required: true, hint: t('attributes.attributeHint'), validate: (v) => (/^[A-Za-z][A-Za-z0-9_.-]{0,127}$/.test(String(v)) ? undefined : t('attributes.attributeInvalid')) },
  { key: 'type', label: t('attributes.type'), type: 'select', required: true, options: () => typeOptions.value },
  { key: 'priority', label: t('attributes.priority'), type: 'number', step: 1, hint: t('attributes.priorityHint') },
  { key: 'expression', label: t('attributes.expression'), type: 'code', required: true, rows: 5, hint: t('attributes.expressionHint') },
])

const defaults = (): FormModel => ({ description: '', attribute: '', type: 'number', priority: 0, expression: '' })
const toPayload = (f: FormModel) => ({ ...f, priority: typeof f.priority === 'number' ? f.priority : 0 })
</script>

<template>
  <ResourcePage
          :extra-actions="(x: ComputedAttribute) => [assignAction(x.id, x.description || x.attribute)]"
    path="/attributes/computed"
    :title="t('attributes.title')"
    :columns="columns"
    :fields="fields"
    :item-name="(a: ComputedAttribute) => a.description || a.attribute"
    :create-label="t('attributes.create')"
    :can-write="canWrite"
    :defaults="defaults"
    :to-payload="toPayload"
    :search-keys="['description', 'attribute', 'expression']"
    lookup="computed"
    :empty-title="t('attributes.empty')"
    :empty-hint="t('attributes.emptyHint')"
    dialog-size="xl"
  >
    <template #cell-expression="{ row }">
      <code class="line-clamp-1 font-mono text-xs">{{ (row as ComputedAttribute).expression }}</code>
    </template>
    <template #form-extra="{ form, set }">
      <ExpressionTools :expression="String(form.expression ?? '')" :type="String(form.type ?? 'number')" :attribute="String(form.attribute ?? '')" :disabled="!canWrite" @apply="set('expression', $event)" />
    </template>
  </ResourcePage>
  <AssignOwnersDialog
    v-if="assignTarget"
    v-model:open="assignOpen"
    property-type="attribute"
    :property-id="assignTarget.id"
    :title="t('assign.title', { name: assignTarget.name })"
    :readonly="assignReadonly"
  />
</template>
