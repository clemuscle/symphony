<template>
  <section v-if="data && (data.provider || data.secrets.length)">
    <h4>Secrets</h4>
    <p class="muted small">
      Écrits dans <code>{{ data.provider }}</code> sous <code>{{ data.prefix }}/</code>, jamais réaffichés.
      La fiche les cite par leur référence ; un déploiement les relit (Docker), External Secrets en moins
      d'une minute (Kubernetes).
    </p>

    <div class="secret" v-for="s in data.secrets" :key="s.name">
      <div class="secret-head">
        <span><AppIcon name="secret" :size="13" /> <strong>{{ s.name }}</strong></span>
        <span class="muted" v-if="s.updated_at">{{ ago(s.updated_at) }}</span>
      </div>
      <div class="key" v-for="k in s.keys" :key="k">
        <div class="key-line">
          <code class="ref" :title="secretRef(data, s.name, k)">#{{ k }}</code>
          <span class="actions">
            <button class="link" @click="copy(secretRef(data, s.name, k))" title="Copier la référence">{{ copied === secretRef(data, s.name, k) ? 'copiée' : 'référence' }}</button>
            <button class="link" @click="edit(s.name, k)">remplacer</button>
            <button class="link danger" :disabled="busy" @click="remove(s.name, k)">supprimer</button>
          </span>
        </div>
        <div class="uses muted">{{ uses[secretRef(data, s.name, k)] ? usageLabel(uses[secretRef(data, s.name, k)]) : 'pas dans la fiche' }}</div>
      </div>
    </div>

    <div class="missing" v-for="m in absent" :key="m.ref">
      <AppIcon name="warning" :size="13" /> <code>{{ m.ref }}</code> absent du coffre :
      {{ usageLabel(m.uses) }} : le déploiement échouera
    </div>

    <form class="secret-form" @submit.prevent="save" v-if="data.provider">
      <input v-model="form.name" placeholder="nom (db)" pattern="[a-z0-9][a-z0-9_\-]{0,62}" required :disabled="busy" />
      <input v-model="form.key" placeholder="clé (password)" pattern="[A-Za-z_][A-Za-z0-9_.\-]{0,62}" required :disabled="busy" />
      <input v-model="form.value" type="password" autocomplete="new-password" placeholder="valeur" required :disabled="busy" ref="valueInput" />
      <button class="btn-ghost" type="submit" :disabled="busy">{{ busy ? 'Écriture…' : 'Enregistrer' }}</button>
    </form>
    <div class="feedback ok" v-if="saved">
      Enregistré. Dans la fiche : <code>{{ saved }}</code>
    </div>
    <div class="feedback err" v-if="error"><AppIcon name="error" /> {{ error }}</div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { api, errorMessage } from '../api'
import { ago } from '../lib/admin'
import { missing, secretRef, usageLabel, usages } from '../lib/secrets'
import type { ProjectSecrets, Service } from '../types'
import AppIcon from './AppIcon.vue'

const props = defineProps<{ project: string; service: Service | null }>()

const data = ref<ProjectSecrets | null>(null)
const uses = computed(() => usages(props.service))
const absent = computed(() => (data.value ? missing(data.value, props.service) : []))

async function load() {
  try {
    const { data: d } = await api.listSecrets(props.project)
    data.value = d
  } catch (e) {
    data.value = null
    error.value = errorMessage(e)
  }
}

const form = ref({ name: '', key: '', value: '' })
const valueInput = ref<HTMLInputElement | null>(null)
const busy = ref(false)
const error = ref('')
const saved = ref('')
const copied = ref('')

function edit(name: string, key: string) {
  form.value = { name, key, value: '' }
  valueInput.value?.focus()
}

async function save() {
  busy.value = true
  error.value = ''
  saved.value = ''
  try {
    const { data: d } = await api.putSecret(props.project, form.value.name, form.value.key, form.value.value)
    saved.value = d.reference
    form.value = { name: '', key: '', value: '' } // la valeur ne reste pas dans la page
    await load()
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    busy.value = false
  }
}

async function remove(name: string, key: string) {
  const used = uses.value[data.value ? secretRef(data.value, name, key) : '']
  const warn = used ? `\n\nEncore citée par ${usageLabel(used)} : le prochain déploiement échouera.` : ''
  if (!confirm(`Supprimer ${name}#${key} du coffre ?${warn}`)) return
  busy.value = true
  error.value = ''
  try {
    await api.deleteSecret(props.project, name, key)
    await load()
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    busy.value = false
  }
}

// En dernier : immediate appelle load tout de suite, les refs doivent exister
watch(() => props.project, () => { data.value = null; error.value = ''; saved.value = ''; load() }, { immediate: true })

async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    copied.value = text
    setTimeout(() => { if (copied.value === text) copied.value = '' }, 2000)
  } catch { /* presse-papiers indisponible (http) : la référence reste en infobulle */ }
}
</script>

<style scoped>
h4 { font-size: 11px; text-transform: uppercase; color: #aaa; letter-spacing: .08em; margin-bottom: 10px; font-weight: 600; }
.muted { color: #999; }
.small { font-size: 13px; line-height: 1.5; margin-bottom: 10px; }
code { font-size: 12px; background: #f4f4f4; padding: 1px 5px; border-radius: 4px; word-break: break-all; }
.secret { background: #f8f9fb; border-radius: 10px; padding: 10px 12px; margin-bottom: 8px; font-size: 13px; }
.secret-head { display: flex; justify-content: space-between; margin-bottom: 6px; }
.key { padding: 4px 0; font-size: 12px; }
.key-line { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.actions { display: flex; gap: 10px; }
.uses { margin-top: 2px; }
.link { background: none; border: none; color: #667eea; cursor: pointer; font-size: 12px; padding: 0; }
.link.danger { color: #c53030; }
.link:disabled { opacity: .5; cursor: wait; }
.missing { font-size: 12px; color: #b7791f; background: #fffbeb; border-radius: 6px; padding: 6px 10px; margin-bottom: 6px; }
.secret-form { display: grid; grid-template-columns: 1fr 1fr; gap: 6px; margin-top: 8px; }
.secret-form input { padding: 6px 8px; border: 1px solid #e2e2e2; border-radius: 6px; font-size: 13px; min-width: 0; }
.secret-form input[type="password"] { grid-column: 1 / -1; }
.btn-ghost { grid-column: 1 / -1; padding: 6px 12px; background: white; border: 1px solid #e2e2e2; border-radius: 6px; cursor: pointer; font-size: 13px; color: #555; }
.btn-ghost:hover { background: #f5f5f5; }
.feedback { margin-top: 8px; padding: 8px 12px; border-radius: 6px; font-size: 12px; }
.feedback.ok { background: #f0fff4; color: #276749; }
.feedback.err { background: #fff5f5; color: #c53030; }
</style>
