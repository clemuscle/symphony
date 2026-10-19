<template>
  <aside class="panel">
    <div class="panel-header">
      <div>
        <h3>{{ project.name }}</h3>
        <div class="panel-badges">
          <span :class="['tier-badge', tier(project)]"><span class="tier-dot"></span>{{ tier(project) }}</span>
          <span :class="['lifecycle-badge', lifecycle(project)]" v-if="lifecycle(project)" title="Cycle de vie (fiche catalogue)"><AppIcon :name="lifecycle(project)" :size="12" /> {{ lifecycleLabel(lifecycle(project)) }}</span>
          <span class="discovered-badge" v-if="project.discovered_from" :title="'Service existant, découvert dans ' + project.discovered_from"><AppIcon name="discovered" :size="12" /> découvert</span>
        </div>
      </div>
      <button class="close" @click="emit('close')" title="Fermer"><AppIcon name="close" /></button>
    </div>
    <p class="panel-desc" v-if="project.description">{{ project.description }}</p>

    <section>
      <h4>Code et CI</h4>
      <div class="btn-row">
        <a :href="repoWebURL(project)" target="_blank" class="btn-ghost"><AppIcon :name="repoPlatform" /> Repo <AppIcon name="external" :size="13" /></a>
        <a v-if="pipelinesURL(project)" :href="pipelinesURL(project)" target="_blank" class="btn-ghost"><AppIcon name="ci" /> Pipelines <AppIcon name="external" :size="13" /></a>
        <!-- Avec une fiche, la relance passe par ses actions Day-2 -->
        <button class="btn-ghost" v-if="allowed && !svc" @click="triggerPipeline"><AppIcon name="run" /> Relancer la pipeline</button>
      </div>
      <div class="pipeline-status" v-if="pipeline">
        <span>Pipeline #{{ pipeline.id }}</span>
        <span :class="['status-badge', pipeline.status]">{{ pipeline.status }}</span>
      </div>
      <div class="info-row"><span>Repo</span><code>{{ project.repo_path }}</code></div>
      <div class="info-row" v-if="project.stack"><span>Stack</span><code>{{ project.stack }}</code></div>
      <div class="info-row" v-if="project.discovered_from"><span>Découvert dans</span><code>{{ project.discovered_from }}</code></div>
      <div class="info-row" v-for="(v, k) in project.stack_parameters" :key="k">
        <span class="param">{{ k }}</span><code>{{ formatValue(v) }}</code>
      </div>
      <div class="info-row" v-if="project.team"><span>Équipe</span><strong>{{ project.team }}</strong></div>
      <div class="info-row" v-if="project.created_by && !project.discovered_from"><span>Créé par</span><strong>{{ project.created_by }}</strong></div>
    </section>

    <!-- Environnements : un déploiement par environnement, promotion de l'un à l'autre -->
    <section v-if="project.environments.length">
      <h4>Environnements</h4>
      <div class="env-item" v-for="(e, i) in project.environments" :key="e.name">
        <div class="deploy-head">
          <span><strong>{{ e.name }}</strong> <span class="muted">· <AppIcon :name="runtimeKind(e.runtime)" :size="13" /> {{ runtimeLabel(e.runtime) }}</span>
            <span class="lock" v-if="e.protected" title="Protégé : promotion seulement"><AppIcon name="lock" :size="13" /></span>
            <span class="lock" v-if="e.approval === 'lead'" title="Accord d'un lead de l'équipe pour un developer"><AppIcon name="approval" :size="13" /></span></span>
          <span class="muted" v-if="byEnv(e.name)">
            <span :class="['dot', byEnv(e.name)!.status]"></span> {{ byEnv(e.name)!.status }}
          </span>
          <span class="muted" v-else>non déployé</span>
        </div>
        <template v-if="byEnv(e.name)">
          <a v-if="byEnv(e.name)!.url" :href="byEnv(e.name)!.url" target="_blank" class="deploy-url">{{ byEnv(e.name)!.url }} ↗</a>
          <code class="deploy-image">{{ byEnv(e.name)!.image }}</code>
          <div class="infra" v-for="r in byEnv(e.name)!.infra || []" :key="r.kind + r.name">
            <span :class="['dot', healthDot(r.health)]"></span> {{ r.kind }} <code>{{ r.name }}</code>
            <span class="muted">{{ r.health }}</span>
          </div>
        </template>
        <button class="btn-ghost block" v-if="i > 0 && allowed"
          :disabled="!canPromote(i) || promoting"
          :title="canPromote(i) ? '' : 'Rien de sain à promouvoir en ' + project.environments[i - 1].name"
          @click="promote(e.name)">
          <AppIcon name="promote" /> Promouvoir depuis {{ project.environments[i - 1].name }}
        </button>
        <ServiceHealth v-if="healthOf(e.name)" :project="project.name" :health="healthOf(e.name)!" :can-logs="allowed" />
        <ReleaseHistory :project="project.name" :environment="e.name" :releases="releases"
          :current="byEnv(e.name)?.image" :allowed="allowed" :needs-approval="e.approval === 'lead' && !canApprove(project.team)" />
      </div>
      <TaskProgress v-if="promoteTask" :task="promoteTask" />
      <div class="feedback err" v-if="promoteError"><AppIcon name="error" /> {{ promoteError }}</div>
      <RouterLink v-if="allowed" :to="{ path: '/deployments', query: { project: project.name } }" class="btn-ghost block">
        <AppIcon name="deployments" /> Déployer une version
      </RouterLink>
      <div class="muted small" v-else-if="can('developer')">
        Déploiement et actions réservés à l'équipe {{ project.team || 'propriétaire' }} et aux admins.
      </div>
    </section>

    <section v-else>
      <h4>Déploiements</h4>
      <div class="deploy-item" v-for="d in deployments" :key="d.provider + d.id">
        <div class="deploy-head">
          <span><span :class="['dot', d.status]"></span> <AppIcon :name="runtimeKind(d.provider)" :size="13" /> {{ runtimeLabel(d.provider) }}</span>
          <span class="muted">{{ d.status }}<template v-if="d.sync"> · {{ d.sync }} / {{ d.health }}</template></span>
        </div>
        <a v-if="d.url" :href="d.url" target="_blank" class="deploy-url">{{ d.url }} ↗</a>
        <code class="deploy-image">{{ d.image }}</code>
      </div>
      <div class="muted small" v-if="!deployments.length">Aucun déploiement.</div>
      <ServiceHealth v-if="healthOf('')" :project="project.name" :health="healthOf('')!" :can-logs="allowed" />
      <ReleaseHistory :project="project.name" environment="" :releases="releases"
        :current="deployments[0]?.image" :allowed="allowed" />
      <RouterLink v-if="allowed" :to="{ path: '/deployments', query: { project: project.name } }" class="btn-ghost block">
        <AppIcon name="deployments" /> Déployer une version
      </RouterLink>
      <div class="muted small" v-else-if="can('developer')">
        Déploiement et actions réservés à l'équipe {{ project.team || 'propriétaire' }} et aux admins.
      </div>
    </section>

    <!-- Secrets de l'appli : réservés à l'équipe (l'API refuse aux autres) -->
    <ProjectSecrets v-if="allowed && !visitMode" :project="project.name" :service="svc ?? null" />

    <template v-if="svc">
      <section>
        <h4>Équipe</h4>
        <div class="info-row"><span><AppIcon name="user" /> Owner</span><strong>{{ svc.metadata.owner }}</strong></div>
        <div class="info-row" v-if="svc.metadata.team?.slack"><span><AppIcon name="chat" /> Slack</span><code>{{ svc.metadata.team.slack }}</code></div>
        <div class="info-row" v-if="svc.metadata.team?.email">
          <span><AppIcon name="mail" /> Email</span><a :href="'mailto:' + svc.metadata.team.email">{{ svc.metadata.team.email }}</a>
        </div>
        <div class="tags" v-if="svc.metadata.tags?.length">
          <span class="tag" v-for="t in svc.metadata.tags" :key="t">{{ t }}</span>
        </div>
      </section>

      <section v-if="svc.spec.slo?.availability">
        <h4>SLO</h4>
        <div class="slo-grid">
          <div class="slo-card">
            <div class="slo-value">{{ svc.spec.slo.availability }}</div>
            <div class="slo-label">Disponibilité</div>
          </div>
          <div class="slo-card" v-if="svc.spec.slo.latency_p99">
            <div class="slo-value">{{ svc.spec.slo.latency_p99 }}</div>
            <div class="slo-label">Latence p99</div>
          </div>
        </div>
      </section>

      <section v-if="svc.spec.dependencies?.length">
        <h4>Dépendances</h4>
        <div class="dep-item" v-for="dep in svc.spec.dependencies" :key="dep.service">
          <span class="dep-type"><AppIcon :name="dep.type" /> {{ dep.type }}</span>
          <span class="dep-name">{{ dep.service }}</span>
        </div>
      </section>

      <section v-if="extraLinks.length">
        <h4>Liens</h4>
        <a v-for="l in extraLinks" :key="l.title" :href="l.url" target="_blank" class="link-item">
          <AppIcon :name="l.icon" fallback="link" /> {{ l.title }} <AppIcon class="link-arrow" name="external" :size="13" />
        </a>
      </section>

      <section v-if="svc.spec.actions?.length">
        <h4>Actions Day-2</h4>
        <DayTwoAction v-for="action in svc.spec.actions" :key="action.name"
          :action="action" :project="project.name" :allowed="allowed" />
      </section>
    </template>

    <section>
      <h4>Fiche catalogue</h4>
      <p class="muted small">
        Les métadonnées (équipe, tier, SLO, liens, actions) viennent de
        <code>catalog-info.yaml</code> dans le repo : l'équipe les modifie par un commit.
      </p>
      <a :href="ficheURL(project)" target="_blank" class="btn-ghost block"><AppIcon name="edit" /> Modifier catalog-info.yaml <AppIcon name="external" :size="13" /></a>
    </section>

    <section v-if="can('admin')">
      <h4>Zone dangereuse</h4>
      <button class="btn-ghost btn-danger block" :disabled="deleting" @click="deleteProject">
        <AppIcon :name="project.discovered_from ? 'remove' : 'delete'" />
        {{ deleting ? 'Suppression…' : project.discovered_from ? 'Retirer de Symphony' : 'Supprimer le projet' }}
      </button>
      <p class="muted small" v-if="project.discovered_from">
        Service existant : son repo et ses images restent. Pour qu'il ne revienne pas au scan suivant,
        retirer sa fiche ou exclure son repo de <code>catalogue.discovery</code>.
      </p>
    </section>
  </aside>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { api, errorMessage, visitMode } from '../api'
import { ficheURL, healthDot, lifecycle, lifecycleLabel, pipelinesURL, repoWebURL, runtimeKind, runtimeLabel, tier } from '../lib/projects'
import AppIcon from './AppIcon.vue'
import { formatValue } from '../lib/parameters'
import { can, canApprove, canOperate } from '../stores/session'
import { activeTaskFor, allTasks, taskStore, trackTask } from '../stores/tasks'
import type { Deployment, Project, Release, ServiceHealth as Health } from '../types'
import DayTwoAction from './DayTwoAction.vue'
import ProjectSecrets from './ProjectSecrets.vue'
import ReleaseHistory from './ReleaseHistory.vue'
import ServiceHealth from './ServiceHealth.vue'
import TaskProgress from './TaskProgress.vue'

const props = defineProps<{ project: Project; deployments: Deployment[] }>()
const emit = defineEmits<{ close: [] }>()

const svc = computed(() => props.project.service)
// Logo de la forge du repo (GitLab, GitHub)
const repoPlatform = computed(() => (repoWebURL(props.project).includes('github') ? 'github' : 'gitlab'))
const allowed = computed(() => canOperate(props.project.team))
const deleting = computed(() => !!props.project.deleting || !!activeTaskFor(props.project.name, 'delete_project'))
// Repo et Pipelines ont déjà leurs boutons
const extraLinks = computed(() =>
  (svc.value?.spec.links ?? []).filter(l => !['Repository', 'Pipelines'].includes(l.title)))

// Environnements : le déploiement de chacun, et la promotion depuis le précédent
const byEnv = (env: string) => props.deployments.find(d => d.environment === env)
const canPromote = (i: number) => byEnv(props.project.environments[i - 1].name)?.status === 'running'
const promoting = ref(false)
const promoteError = ref('')
const promoteTaskId = ref<number | null>(null)
const promoteTask = computed(() => (promoteTaskId.value ? taskStore.byId[promoteTaskId.value] : undefined))

async function promote(to: string) {
  promoting.value = true
  promoteError.value = ''
  try {
    const { data } = await api.promote(props.project.name, to)
    promoteTaskId.value = trackTask(data)
  } catch (e) {
    promoteError.value = errorMessage(e)
  } finally {
    promoting.value = false
  }
}

// Historique des déploiements du projet (retour arrière), relu à chaque
// déploiement du projet qui se termine
const releases = ref<Release[]>([])
async function loadReleases() {
  try {
    const { data } = await api.listReleases({ project: props.project.name, limit: 200 })
    releases.value = data ?? []
  } catch { releases.value = [] }
}
const finishedDeploys = computed(() => allTasks.value.filter(t =>
  t.kind === 'deploy' && t.resource === props.project.name && (t.status === 'SUCCESS' || t.status === 'FAILED')).length)
watch([() => props.project.name, finishedDeploys], loadReleases, { immediate: true })

// Santé de chaque environnement (métriques du runtime), relue toutes les 30 s
const health = ref<Health[]>([])
const healthOf = (env: string) => health.value.find(h => h.environment === env)
async function loadHealth() {
  if (visitMode) return
  try {
    const { data } = await api.projectHealth(props.project.name)
    health.value = data ?? []
  } catch { health.value = [] }
}
let healthTimer: ReturnType<typeof setInterval> | undefined
watch(() => props.project.name, () => { health.value = []; loadHealth() }, { immediate: true })
healthTimer = setInterval(loadHealth, 30000)
onUnmounted(() => clearInterval(healthTimer))

// Relance manuelle de la pipeline (projet sans fiche) : suivie par sondage
const pipeline = ref<{ id: string; status: string } | null>(null)
let pollTimer: ReturnType<typeof setTimeout> | undefined
onUnmounted(() => clearTimeout(pollTimer))

async function triggerPipeline() {
  try {
    const { data } = await api.triggerPipeline(props.project.name, props.project.branch || 'main')
    pipeline.value = { id: data.id, status: 'pending' }
    pollPipeline(data.id)
  } catch (e) {
    alert('Erreur : ' + errorMessage(e))
  }
}

function pollPipeline(id: string, attempts = 0) {
  if (attempts > 60) return
  pollTimer = setTimeout(async () => {
    try {
      const { data } = await api.getPipelineStatus(props.project.repo_path, id)
      pipeline.value = { id, status: data.status }
      if (!['success', 'failed', 'canceled'].includes(data.status)) pollPipeline(id, attempts + 1)
    } catch { /* réessayé au prochain tour */ }
  }, 5000)
}

async function deleteProject() {
  const p = props.project
  const question = p.discovered_from
    ? `Retirer ${p.name} de Symphony ?\n\nSes déploiements faits par Symphony seront supprimés. Le repo ${p.repo_path} et ses images restent.`
    : `Supprimer définitivement ${p.name} ?\n\nSes déploiements (conteneurs, Application Argo CD, manifests), le repo ${p.repo_path}, ses images et sa fiche catalogue seront supprimés.`
  if (!confirm(question)) return
  try {
    const { data } = await api.deleteProject(p.name)
    trackTask(data)
  } catch (e) {
    alert('Erreur : ' + errorMessage(e))
  }
}
</script>

<style scoped>
.panel { position: fixed; right: 0; top: 56px; width: 420px; max-width: 100vw; height: calc(100vh - 56px); background: white; border-left: 1px solid #e2e2e2; padding: 24px; overflow-y: auto; box-shadow: -8px 0 24px #0001; z-index: 50; }
.panel-header { display: flex; justify-content: space-between; align-items: flex-start; margin-bottom: 10px; }
.panel-header h3 { font-size: 20px; font-weight: 700; margin-bottom: 6px; }
.panel-badges { display: flex; gap: 6px; }
.panel-desc { font-size: 14px; color: #666; margin-bottom: 18px; }
.close { background: none; border: none; font-size: 20px; cursor: pointer; color: #aaa; }
section { margin-bottom: 20px; padding-bottom: 20px; border-bottom: 1px solid #f0f0f0; }
section:last-child { border-bottom: none; }
h4 { font-size: 11px; text-transform: uppercase; color: #aaa; letter-spacing: .08em; margin-bottom: 10px; font-weight: 600; }
.btn-ghost { padding: 6px 12px; background: white; border: 1px solid #e2e2e2; border-radius: 6px; cursor: pointer; font-size: 13px; color: #555; text-decoration: none; display: inline-block; }
.btn-ghost:hover { background: #f5f5f5; }
.btn-ghost.block { display: block; width: 100%; text-align: center; margin-top: 10px; }
.btn-danger { color: #c53030; border-color: #feb2b2; }
.btn-danger:hover { background: #fff5f5; }
.btn-danger:disabled { opacity: .6; cursor: wait; }
.btn-row { display: flex; gap: 8px; flex-wrap: wrap; margin-bottom: 10px; }
.muted { color: #999; }
.small { font-size: 13px; line-height: 1.5; }
.small code { font-size: 12px; background: #f4f4f4; padding: 1px 5px; border-radius: 4px; }
.info-row { display: flex; justify-content: space-between; align-items: center; padding: 5px 0; font-size: 14px; gap: 10px; }
.info-row span { color: #888; }
.info-row span.param { padding-left: 12px; font-size: 13px; }
.info-row a { color: #667eea; text-decoration: none; font-size: 13px; }
.info-row code { font-size: 12px; background: #f4f4f4; padding: 2px 6px; border-radius: 4px; }
.pipeline-status { display: flex; align-items: center; gap: 10px; margin-bottom: 10px; font-size: 13px; color: #666; padding: 8px 12px; background: #f8f9fb; border-radius: 8px; }
.status-badge { padding: 2px 10px; border-radius: 20px; font-size: 12px; font-weight: 500; background: #fffbeb; color: #92400e; }
.status-badge.success { background: #f0fff4; color: #276749; }
.status-badge.failed { background: #fff5f5; color: #c53030; }
.status-badge.running { background: #ebf8ff; color: #2b6cb0; }
.infra { font-size: 12px; margin-top: 6px; display: flex; align-items: center; gap: 6px; }
.infra code { font-size: 11px; }
.env-item { background: #f8f9fb; border-radius: 10px; padding: 12px; margin-bottom: 8px; font-size: 13px; }
.lock { margin-left: 4px; }
.feedback { margin-top: 8px; padding: 8px 12px; border-radius: 6px; font-size: 13px; }
.feedback.err { background: #fff5f5; color: #c53030; }
.deploy-item { background: #f8f9fb; border-radius: 10px; padding: 12px; margin-bottom: 8px; font-size: 13px; }
.deploy-head { display: flex; justify-content: space-between; margin-bottom: 6px; }
.deploy-url { display: block; color: #667eea; text-decoration: none; font-weight: 500; margin-bottom: 4px; word-break: break-all; }
.deploy-image { font-size: 11px; color: #888; word-break: break-all; }
.tags { display: flex; gap: 6px; flex-wrap: wrap; margin-top: 8px; }
.tag { font-size: 11px; background: #f4f4f4; padding: 2px 8px; border-radius: 20px; color: #555; }
.slo-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.slo-card { background: #f0fff4; border-radius: 10px; padding: 12px; text-align: center; }
.slo-value { font-size: 18px; font-weight: 700; color: #276749; }
.slo-label { font-size: 11px; color: #888; margin-top: 2px; }
.dep-item { display: flex; justify-content: space-between; padding: 8px 12px; background: #f8f9fb; border-radius: 8px; margin-bottom: 6px; font-size: 14px; }
.dep-type { color: #888; font-size: 13px; }
.dep-name { font-weight: 500; }
.link-item { display: flex; justify-content: space-between; align-items: center; color: #667eea; text-decoration: none; padding: 10px 12px; border-radius: 8px; font-size: 14px; margin-bottom: 4px; transition: background .1s; }
.link-item:hover { background: #f0f4ff; }
.link-arrow { color: #aaa; }
</style>
