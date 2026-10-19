<template>
  <div class="health" v-if="health.metrics_provider || health.logs_provider">
    <div class="health-head" v-if="health.metrics_provider">
      <span :class="['dot', state]" :title="stateLabel"></span>
      <span class="muted" v-if="s && s.request_rate == null">pas de trafic (5 min)<template v-if="s.up != null"> · {{ percent(s.up, 0) }} des instances répondent</template></span>
      <template v-else-if="s">
        <span title="Requêtes par seconde (5 min)">{{ rate(s.request_rate) }}</span>
        <span :class="{ bad: (s.error_ratio ?? 0) > 0.01 }" title="Réponses 5xx (5 min)">{{ percent(s.error_ratio) }} d'erreurs</span>
        <span :class="{ bad: health.slo?.latency_met === false }" title="Latence p99 (5 min)">p99 {{ latency(s.latency_p99) }}</span>
        <svg v-if="path" class="spark" viewBox="0 0 120 24" preserveAspectRatio="none" aria-label="Requêtes, dernière heure">
          <path :d="path" fill="none" stroke="currentColor" stroke-width="1.5" />
        </svg>
      </template>
      <span class="muted" v-else-if="!health.error">pas encore de mesure</span>
    </div>
    <div class="slo" v-if="health.slo && s">
      <span :class="sloClass(health.slo.availability_met)" v-if="health.slo.availability_target != null">
        disponibilité {{ percent(s.availability, 3) }} / {{ percent(health.slo.availability_target, 3) }} ({{ s.window }})
      </span>
      <span :class="sloClass(health.slo.latency_met)" v-if="health.slo.latency_p99_target != null">
        p99 ≤ {{ latency(health.slo.latency_p99_target) }}
      </span>
      <span class="muted" v-if="health.slo.error_budget_left != null">
        budget d'erreur : {{ health.slo.error_budget_left < 0 ? 'épuisé' : percent(health.slo.error_budget_left, 0) + ' restant' }}
      </span>
    </div>
    <div class="err" v-if="health.error"><AppIcon name="warning" :size="12" /> {{ health.error }}</div>

    <template v-if="health.logs_provider && canLogs">
      <button class="link" @click="toggleLogs">{{ open ? 'Masquer les journaux' : 'Journaux' }}</button>
      <div class="logs" v-if="open">
        <div class="logs-bar">
          <label><input type="checkbox" v-model="errorsOnly" @change="loadLogs" /> erreurs</label>
          <select v-model="since" @change="loadLogs">
            <option value="15m">15 min</option><option value="1h">1 h</option><option value="6h">6 h</option><option value="24h">24 h</option>
          </select>
          <input v-model="search" placeholder="chercher" @keyup.enter="loadLogs" />
          <button class="link" @click="loadLogs" :disabled="loading"><AppIcon name="refresh" :size="12" /></button>
        </div>
        <div class="err" v-if="logsError"><AppIcon name="error" :size="12" /> {{ logsError }}</div>
        <pre v-else-if="lines.length"><template v-for="l in lines" :key="l.time + l.line"><span class="t">{{ time(l.time) }}</span> {{ l.line }}
</template></pre>
        <div class="muted" v-else-if="!loading">Aucune ligne{{ errorsOnly ? " d'erreur" : '' }} sur {{ since }}.</div>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { api, errorMessage } from '../api'
import { latency, level, percent, rate, sparkline } from '../lib/health'
import type { LogLine, ServiceHealth } from '../types'
import AppIcon from './AppIcon.vue'

const props = defineProps<{ project: string; health: ServiceHealth; canLogs: boolean }>()

const s = computed(() => props.health.signals)
const state = computed(() => ({ ok: 'running', warn: 'deploying', error: 'error', unknown: '' })[level(props.health)])
const stateLabel = computed(() => ({ ok: 'sain', warn: 'à surveiller', error: 'en difficulté', unknown: 'sans mesure' })[level(props.health)])
const path = computed(() => sparkline((s.value?.requests ?? []).map(p => p.value)))
const sloClass = (met: boolean | undefined) => (met === false ? 'bad' : met ? 'good' : 'muted')

const open = ref(false)
const errorsOnly = ref(true)
const since = ref('1h')
const search = ref('')
const lines = ref<LogLine[]>([])
const loading = ref(false)
const logsError = ref('')

function toggleLogs() {
  open.value = !open.value
  if (open.value) loadLogs()
}

async function loadLogs() {
  loading.value = true
  logsError.value = ''
  try {
    const { data } = await api.projectLogs(props.project, {
      environment: props.health.environment, errors: errorsOnly.value, q: search.value || undefined, since: since.value, limit: 200,
    })
    lines.value = data ?? []
  } catch (e) {
    logsError.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

const time = (iso: string) => new Date(iso).toLocaleTimeString('fr-FR')
</script>

<style scoped>
.health { margin-top: 8px; font-size: 12px; }
.health-head { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.slo { display: flex; gap: 10px; flex-wrap: wrap; margin-top: 4px; }
.good { color: #276749; }
.bad { color: #c53030; font-weight: 500; }
.muted { color: #999; }
.err { color: #b7791f; margin-top: 4px; }
.spark { width: 80px; height: 18px; color: #667eea; }
.link { background: none; border: none; color: #667eea; cursor: pointer; font-size: 12px; padding: 0; margin-top: 6px; }
.logs { margin-top: 6px; }
.logs-bar { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; margin-bottom: 6px; }
.logs-bar input:not([type]) { flex: 1; min-width: 80px; padding: 3px 6px; border: 1px solid #e2e2e2; border-radius: 4px; font-size: 12px; }
.logs-bar select { font-size: 12px; }
pre { background: #1a1a2e; color: #e2e8f0; font-size: 11px; padding: 8px; border-radius: 6px; max-height: 240px; overflow: auto; white-space: pre-wrap; word-break: break-all; }
.t { color: #a0aec0; }
.dot { width: 8px; height: 8px; border-radius: 50%; background: #cbd5e0; display: inline-block; }
.dot.running { background: #38a169; }
.dot.deploying { background: #d69e2e; }
.dot.error { background: #e53e3e; }
</style>
