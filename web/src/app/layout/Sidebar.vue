<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import {
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuPortal,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuRoot,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  DropdownMenuItemIndicator,
} from 'reka-ui'
import { Check, ChevronsUpDown, LogOut, PanelLeftClose, PanelLeftOpen, Plus, Sparkles, UserRound } from '@lucide/vue'
import { useSession } from '@/shared/session/session'
import { usePreferences } from '@/shared/session/preferences'
import { canAll } from '@/shared/session/permissions'
import { SUPPORTED_LOCALES } from '@/shared/i18n'
import { toast } from '@/shared/composables/toast'
import type { ThemePref } from '@/shared/api/types'
import { QUICK_CREATE, visibleNav } from '../nav'
import { useAssistant } from '@/modules/assistant/store'
import PoweredBy from './PoweredBy.vue'

const props = defineProps<{ collapsed?: boolean; mobile?: boolean }>()
const emit = defineEmits<{ toggleCollapse: []; navigate: [] }>()
const { t } = useI18n()
const session = useSession()
const prefs = usePreferences()
const router = useRouter()
const route = useRoute()
const assistant = useAssistant()

const groups = computed(() => visibleNav(session.principal))
const quick = computed(() => QUICK_CREATE.filter((q) => canAll(session.principal, q.caps)))
const compact = computed(() => props.collapsed && !props.mobile)
const initials = computed(() =>
  (session.principal?.name || session.principal?.email || '?')
    .split(/\s+/)
    .map((s) => s[0])
    .slice(0, 2)
    .join('')
    .toUpperCase(),
)

function isActive(to: string) {
  return route.path === to || route.path.startsWith(`${to}/`)
}

async function setTheme(v: unknown) {
  try {
    await session.updatePreferences({ theme: String(v) as ThemePref })
  } catch (e) {
    toast.fromError(e)
  }
}
async function setLanguage(v: unknown) {
  try {
    await session.updatePreferences({ language: String(v) })
  } catch (e) {
    toast.fromError(e)
  }
}
async function logout() {
  await session.logout()
  await router.push({ name: 'login' })
}
function openAssistant() {
  emit('navigate')
  assistant.openPanel()
}
function go(to: string) {
  emit('navigate')
  void router.push(to)
}
</script>

<template>
  <div class="flex h-full flex-col bg-bg" :class="compact ? 'w-[var(--tc-sidebar-collapsed)] px-2' : mobile ? 'w-full px-3' : 'w-[var(--tc-sidebar-width)] px-4'">
    <div class="flex h-[60px] shrink-0 items-center gap-2" :class="compact ? 'justify-center' : 'justify-between'">
      <RouterLink to="/fleet" class="flex items-center gap-2 rounded-md text-lg font-bold" :aria-label="t('app.name')" @click="emit('navigate')">
        <svg viewBox="0 0 32 32" class="size-7 shrink-0" aria-hidden="true">
          <circle cx="16" cy="16" r="15" fill="var(--tc-primary)" />
          <path d="M10 22 16 8l6 14-6-3.5z" fill="#202124" />
        </svg>
        <span v-if="!compact">{{ t('app.name') }}</span>
      </RouterLink>
      <button
        v-if="!mobile && !compact"
        type="button"
        class="inline-flex size-8 items-center justify-center rounded-md text-muted hover:bg-bg-hover hover:text-fg"
        :aria-label="t('nav.collapse')"
        :title="t('nav.collapse')"
        @click="emit('toggleCollapse')"
      >
        <PanelLeftClose class="size-4" aria-hidden="true" />
      </button>
    </div>
    <button
      v-if="compact"
      type="button"
      class="mx-auto mb-2 inline-flex size-9 items-center justify-center rounded-md text-muted hover:bg-bg-hover hover:text-fg"
      :aria-label="t('nav.expand')"
      :title="t('nav.expand')"
      @click="emit('toggleCollapse')"
    >
      <PanelLeftOpen class="size-4" aria-hidden="true" />
    </button>

    <DropdownMenuRoot v-if="quick.length">
      <DropdownMenuTrigger
        class="mb-4 flex h-8 shrink-0 items-center justify-center gap-1.5 rounded-md border border-border-strong bg-surface text-[13px] font-medium text-fg transition-colors hover:border-border-hover hover:bg-surface-muted active:bg-neutral-soft data-[state=open]:bg-surface-muted"
        :class="compact ? 'mx-auto w-8' : 'w-full'"
        :aria-label="t('nav.add')"
        data-testid="quick-add"
      >
        <Plus class="size-4 text-primary-text" aria-hidden="true" />
        <span v-if="!compact">{{ t('nav.add') }}</span>
      </DropdownMenuTrigger>
      <DropdownMenuPortal>
        <DropdownMenuContent :side-offset="6" align="start" class="z-50 min-w-52 rounded-lg border border-border bg-surface-raised p-1 text-[13px] shadow-pop">
          <DropdownMenuItem v-for="q in quick" :key="q.to" class="flex cursor-pointer items-center gap-2 rounded-md px-2.5 py-1.5 outline-none data-[highlighted]:bg-bg-hover" @select="go(q.to)">
            <Plus class="size-3.5 text-primary-text" aria-hidden="true" />{{ t(q.labelKey) }}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenuPortal>
    </DropdownMenuRoot>

    <nav class="tc-scroll -mx-1 min-h-0 flex-1 overflow-y-auto px-1 pb-4" :aria-label="t('nav.main')">
      <button
        v-if="mobile && assistant.available"
        type="button"
        class="mb-3 flex h-8 w-full items-center gap-2.5 rounded-md border border-violet-border bg-violet-soft px-2.5 text-[13px] font-medium text-violet-text"
        data-testid="nav-assistant"
        @click="openAssistant"
      >
        <Sparkles class="size-4 shrink-0" aria-hidden="true" />{{ t('assistant.title') }}
      </button>
      <div v-for="(g, gi) in groups" :key="gi" class="mb-3">
        <p v-if="g.labelKey && !compact" class="mt-2 mb-1 px-2.5 text-xs font-medium text-muted">
          {{ t(g.labelKey) }}
        </p>
        <hr v-else-if="g.labelKey" class="mx-2 my-2 border-border" />
        <ul class="space-y-0.5">
          <li v-for="item in g.items" :key="item.to">
            <RouterLink
              :to="item.to"
              class="group/nav flex h-9 items-center gap-2.5 rounded-md border text-[13px] font-medium transition-colors"
              :class="[compact ? 'justify-center px-0' : 'px-2.5', isActive(item.to) ? 'border-border bg-surface text-fg shadow-xs' : 'border-transparent text-fg/85 hover:bg-bg-hover hover:text-fg']"
              :aria-current="isActive(item.to) ? 'page' : undefined"
              :title="compact ? t(item.labelKey) : undefined"
              :data-testid="`nav-${item.name}`"
              @click="emit('navigate')"
            >
              <component :is="item.icon" class="size-4 shrink-0" :class="isActive(item.to) ? 'text-primary-text' : 'text-muted group-hover/nav:text-fg'" aria-hidden="true" />
              <span :class="compact ? 'sr-only' : 'truncate'">{{ t(item.labelKey) }}</span>
            </RouterLink>
          </li>
        </ul>
      </div>
    </nav>

    <DropdownMenuRoot>
      <DropdownMenuTrigger class="flex shrink-0 items-center gap-2.5 rounded-lg p-2 text-left hover:bg-bg-hover" :class="compact ? 'mb-3 justify-center' : 'mb-1'" data-testid="user-menu">
        <span class="sr-only">{{ t('user.menu') }}:</span>
        <span class="inline-flex size-8 shrink-0 items-center justify-center rounded-md bg-info-soft text-xs font-semibold text-info" aria-hidden="true">{{ initials }}</span>
        <span v-if="!compact" class="min-w-0 flex-1">
          <span class="block truncate text-[13px] font-semibold">{{ session.principal?.tenantName || session.principal?.name || t('user.organisation') }}</span>
          <span class="block truncate text-xs text-muted">{{ session.principal?.email }}</span>
        </span>
        <ChevronsUpDown v-if="!compact" class="size-4 text-muted" aria-hidden="true" />
      </DropdownMenuTrigger>
      <DropdownMenuPortal>
        <DropdownMenuContent side="top" align="start" :side-offset="6" class="z-50 w-60 rounded-lg border border-border bg-surface-raised p-1 text-[13px] shadow-pop">
          <DropdownMenuLabel class="px-2.5 py-1.5">
            <span class="block font-semibold">{{ session.principal?.name }}</span>
            <span class="block text-xs text-muted">
              {{ session.principal ? t(`user.roles.${session.principal.role}`) : '' }}<template v-if="session.principal?.serverAdmin"> · {{ t('user.serverAdmin') }}</template>
            </span>
          </DropdownMenuLabel>
          <DropdownMenuSeparator class="my-1 h-px bg-border" />
          <DropdownMenuItem class="flex cursor-pointer items-center gap-2 rounded-md px-2.5 py-1.5 outline-none data-[highlighted]:bg-bg-hover" @select="go('/settings/account')">
            <UserRound class="size-4" aria-hidden="true" />{{ t('user.account') }}
          </DropdownMenuItem>
          <DropdownMenuSeparator class="my-1 h-px bg-border" />
          <DropdownMenuLabel class="px-2.5 py-1 text-xs text-muted">{{ t('user.theme') }}</DropdownMenuLabel>
          <DropdownMenuRadioGroup :model-value="prefs.themePref" @update:model-value="setTheme">
            <DropdownMenuRadioItem
              v-for="th in ['system', 'light', 'dark']"
              :key="th"
              :value="th"
              class="flex cursor-pointer items-center gap-2 rounded-md py-1.5 pr-2.5 pl-7 outline-none data-[highlighted]:bg-bg-hover relative"
            >
              <DropdownMenuItemIndicator class="absolute left-2"><Check class="size-3.5" aria-hidden="true" /></DropdownMenuItemIndicator>
              {{ t(`user.theme${th[0].toUpperCase()}${th.slice(1)}`) }}
            </DropdownMenuRadioItem>
          </DropdownMenuRadioGroup>
          <DropdownMenuSeparator class="my-1 h-px bg-border" />
          <DropdownMenuLabel class="px-2.5 py-1 text-xs text-muted">{{ t('user.language') }}</DropdownMenuLabel>
          <DropdownMenuRadioGroup :model-value="prefs.locale" @update:model-value="setLanguage">
            <DropdownMenuRadioItem
              v-for="l in SUPPORTED_LOCALES"
              :key="l"
              :value="l"
              class="relative flex cursor-pointer items-center gap-2 rounded-md py-1.5 pr-2.5 pl-7 outline-none data-[highlighted]:bg-bg-hover"
              :lang="l"
            >
              <DropdownMenuItemIndicator class="absolute left-2"><Check class="size-3.5" aria-hidden="true" /></DropdownMenuItemIndicator>
              {{ t(`languages.${l}`) }}
            </DropdownMenuRadioItem>
          </DropdownMenuRadioGroup>
          <DropdownMenuSeparator class="my-1 h-px bg-border" />
          <DropdownMenuItem class="flex cursor-pointer items-center gap-2 rounded-md px-2.5 py-1.5 text-danger outline-none data-[highlighted]:bg-bg-hover" data-testid="logout" @select="logout">
            <LogOut class="size-4" aria-hidden="true" />{{ t('user.logout') }}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenuPortal>
    </DropdownMenuRoot>
    <PoweredBy v-if="!compact" class="mb-3 px-2" />
  </div>
</template>
