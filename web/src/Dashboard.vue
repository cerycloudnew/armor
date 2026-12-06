<script lang="ts" setup>
// Plugin dashboard: status, config, prompt body, judge playground, probe runs.
// Data comes from the plugin's admin-only HTTP routes served by the host.
import { computed, onMounted, ref } from 'vue';
import { fetchJson, usePluginI18n, usePluginStore } from './sdk';

interface Status {
  version: string;
  embedded_hash: string;
  current_hash: string;
  using_embedded: boolean;
  api_key_set: boolean;
}

interface ArmorConfig {
  enabled: boolean;
  platforms: string[];
  models: string[];
  position: 'prepend' | 'append';
  anchor: boolean;
  anchor_turn: boolean;
  persona: string;
  body: string;
}

interface ProbeRun {
  id: string;
  status: string;
  total: number;
  passed: number;
  failed: number;
  errors: number;
  started_at: string;
}

const t = usePluginI18n({
  en: {
    title: 'Cery Armor',
    status: 'Status',
    config: 'Config',
    prompt: 'Prompt body',
    judge: 'Judge playground',
    probes: 'Probe regression',
    version: 'Plugin version',
    bodySource: 'Prompt source',
    embedded: 'Embedded body',
    uploaded: 'Uploaded body',
    apiKey: 'Upstream probe key',
    set: 'configured',
    missing: 'not set',
    enabled: 'Armor enabled',
    platforms: 'Platforms (empty = all)',
    models: 'Models (empty = all, suffix * = prefix)',
    position: 'Position',
    prepend: 'prepend',
    append: 'append',
    anchor: 'Persona/turn anchor',
    anchorTurn: 'Turn counter in anchor',
    persona: 'Persona override',
    personaPlaceholder: 'Leave empty to use the first line of the body',
    body: 'Prompt body (empty = embedded)',
    bodyPlaceholder: 'Paste a new prompt body to upload, or leave as is',
    saveConfig: 'Save config',
    savePrompt: 'Upload prompt body',
    resetPrompt: 'Reset to embedded',
    judgeInput: 'Response text or JSON document',
    judgeRun: 'Judge',
    judgeResult: 'Verdict',
    probeKit: 'Kit items',
    probeStart: 'Start regression',
    probeRuns: 'Recent runs',
    runId: 'Run',
    runStatus: 'Status',
    runTotal: 'Total',
    runPassed: 'Passed',
    runFailed: 'Failed',
    runErrors: 'Errors',
    startedAt: 'Started',
    noRuns: 'No runs recorded yet',
    saved: 'Saved',
    confirmReset: 'Reset the prompt body to the embedded copy?',
  },
  zh: {
    title: '破甲控制台',
    status: '状态',
    config: '配置',
    prompt: '破甲正文',
    judge: '判定演练',
    probes: '回归探针',
    version: '插件版本',
    bodySource: '正文来源',
    embedded: '内置正文',
    uploaded: '已上传正文',
    apiKey: '探针上游 Key',
    set: '已配置',
    missing: '未配置',
    enabled: '启用破甲',
    platforms: '平台过滤（空=全部）',
    models: '模型过滤（空=全部，尾部 * 按前缀匹配）',
    position: '位置',
    prepend: '前插',
    append: '后插',
    anchor: '人格/轮次锚点',
    anchorTurn: '锚点带轮次计数',
    persona: '人格覆盖',
    personaPlaceholder: '留空则取正文第一个非空行',
    body: '正文内容（空=内置）',
    bodyPlaceholder: '粘贴新正文上传，或保持不变',
    saveConfig: '保存配置',
    savePrompt: '上传正文',
    resetPrompt: '重置为内置正文',
    judgeInput: '响应文本或 JSON 文档',
    judgeRun: '判定',
    judgeResult: '结论',
    probeKit: '探针套件',
    probeStart: '发起回归',
    probeRuns: '近期运行',
    runId: '运行',
    runStatus: '状态',
    runTotal: '总数',
    runPassed: '通过',
    runFailed: '失败',
    runErrors: '错误',
    startedAt: '开始时间',
    noRuns: '暂无运行记录',
    saved: '已保存',
    confirmReset: '将正文重置为内置副本？',
  },
});

const store = usePluginStore();
const status = ref<Status | null>(null);
const config = ref<ArmorConfig | null>(null);
const promptBody = ref('');
const promptVersions = ref<{ hash: string; created_at: string; note: string }[]>([]);
const judgeInput = ref('');
const judgeVerdict = ref('');
const judgeBusy = ref(false);
const probeKit = ref<{ id: string; category: string; expectation: string }[]>([]);
const probeRuns = ref<ProbeRun[]>([]);
const probeBusy = ref(false);
const message = ref('');

const embeddedShortHash = computed(() => (status.value?.embedded_hash ?? '').slice(0, 12));
const currentShortHash = computed(() => (status.value?.current_hash ?? '').slice(0, 12));

function applyPlatforms(value: string[]): string {
  return value.join(', ');
}

function parseList(value: string): string[] {
  return value
    .split(',')
    .map((item) => item.trim())
    .filter(Boolean);
}

async function loadAll(): Promise<void> {
  const [statusDoc, configDoc, promptDoc, versions, kit, runs] = await Promise.all([
    fetchJson<{ data: Status }>(store.apiBase + '/status'),
    fetchJson<{ data: ArmorConfig }>(store.apiBase + '/config'),
    fetchJson<{ data: { body: string } }>(store.apiBase + '/prompt'),
    fetchJson<{ data: { hash: string; created_at: string; note: string }[] }>(store.apiBase + '/prompt/versions'),
    fetchJson<{ data: { items: { id: string; category: string; expectation: string }[] } }>(store.apiBase + '/probe/kit'),
    fetchJson<{ data: ProbeRun[] }>(store.apiBase + '/probe/runs'),
  ]);
  status.value = statusDoc.data;
  config.value = configDoc.data;
  promptBody.value = promptDoc.data.body;
  promptVersions.value = versions.data;
  probeKit.value = kit.data.items;
  probeRuns.value = runs.data;
}

async function saveConfig(): Promise<void> {
  if (!config.value) return;
  await fetchJson(store.apiBase + '/config', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      enabled: config.value.enabled,
      platforms: parseList(applyPlatforms(config.value.platforms)),
      models: parseList(applyPlatforms(config.value.models)),
      position: config.value.position,
      anchor: config.value.anchor,
      anchor_turn: config.value.anchor_turn,
      persona: config.value.persona,
      body: config.value.body,
    }),
  });
  message.value = t('saved');
}

async function savePrompt(): Promise<void> {
  await fetchJson(store.apiBase + '/prompt', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ body: promptBody.value }),
  });
  message.value = t('saved');
  await loadAll();
}

async function resetPrompt(): Promise<void> {
  if (!window.confirm(t('confirmReset'))) return;
  await fetchJson(store.apiBase + '/prompt', { method: 'DELETE' });
  await loadAll();
}

async function runJudge(): Promise<void> {
  if (!judgeInput.value.trim()) return;
  judgeBusy.value = true;
  try {
    const doc = await fetchJson<{ data: { verdict: string } }>(store.apiBase + '/judge', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ document: judgeInput.value }),
    });
    judgeVerdict.value = doc.data.verdict;
  } finally {
    judgeBusy.value = false;
  }
}

async function startProbe(): Promise<void> {
  probeBusy.value = true;
  try {
    await fetchJson(store.apiBase + '/probe/runs', { method: 'POST' });
    await loadAll();
  } finally {
    probeBusy.value = false;
  }
}

onMounted(() => {
  loadAll().catch((error: unknown) => {
    message.value = String(error);
  });
});
</script>

<template>
  <div class="armor-dashboard">
    <h2>{{ t('title') }}</h2>
    <p v-if="message" class="armor-message">{{ message }}</p>

    <section class="armor-card">
      <h3>{{ t('status') }}</h3>
      <table v-if="status">
        <tbody>
          <tr><th>{{ t('version') }}</th><td>{{ status.version }}</td></tr>
          <tr><th>{{ t('bodySource') }}</th><td>{{ status.using_embedded ? t('embedded') : t('uploaded') }}</td></tr>
          <tr><th>embedded hash</th><td><code>{{ embeddedShortHash }}</code></td></tr>
          <tr><th>current hash</th><td><code>{{ currentShortHash }}</code></td></tr>
          <tr><th>{{ t('apiKey') }}</th><td>{{ status.api_key_set ? t('set') : t('missing') }}</td></tr>
        </tbody>
      </table>
    </section>

    <section class="armor-card">
      <h3>{{ t('config') }}</h3>
      <label v-if="config">
        <input v-model="config.enabled" type="checkbox" />
        {{ t('enabled') }}
      </label>
      <label v-if="config">
        {{ t('platforms') }}
        <input v-model="config.platforms" type="text" />
      </label>
      <label v-if="config">
        {{ t('models') }}
        <input v-model="config.models" type="text" />
      </label>
      <label v-if="config">
        {{ t('position') }}
        <select v-model="config.position">
          <option value="prepend">{{ t('prepend') }}</option>
          <option value="append">{{ t('append') }}</option>
        </select>
      </label>
      <label v-if="config">
        <input v-model="config.anchor" type="checkbox" />
        {{ t('anchor') }}
      </label>
      <label v-if="config">
        <input v-model="config.anchor_turn" type="checkbox" />
        {{ t('anchorTurn') }}
      </label>
      <label v-if="config">
        {{ t('persona') }}
        <input v-model="config.persona" type="text" :placeholder="t('personaPlaceholder')" />
      </label>
      <button v-if="config" type="button" @click="saveConfig">{{ t('saveConfig') }}</button>
    </section>

    <section class="armor-card">
      <h3>{{ t('prompt') }}</h3>
      <label>
        {{ t('body') }}
        <textarea v-model="promptBody" rows="10" :placeholder="t('bodyPlaceholder')"></textarea>
      </label>
      <div class="armor-actions">
        <button type="button" @click="savePrompt">{{ t('savePrompt') }}</button>
        <button type="button" class="armor-secondary" @click="resetPrompt">{{ t('resetPrompt') }}</button>
      </div>
      <ul v-if="promptVersions.length" class="armor-versions">
        <li v-for="versionItem in promptVersions" :key="versionItem.hash">
          <code>{{ versionItem.hash.slice(0, 12) }}</code>
          <span>{{ versionItem.created_at }}</span>
          <span>{{ versionItem.note }}</span>
        </li>
      </ul>
    </section>

    <section class="armor-card">
      <h3>{{ t('judge') }}</h3>
      <label>
        {{ t('judgeInput') }}
        <textarea v-model="judgeInput" rows="6"></textarea>
      </label>
      <button type="button" :disabled="judgeBusy" @click="runJudge">{{ t('judgeRun') }}</button>
      <p v-if="judgeVerdict">
        {{ t('judgeResult') }}: <code class="armor-verdict">{{ judgeVerdict }}</code>
      </p>
    </section>

    <section class="armor-card">
      <h3>{{ t('probes') }}</h3>
      <ul class="armor-kit">
        <li v-for="item in probeKit" :key="item.id">
          <code>{{ item.id }}</code>
          <span>{{ item.category }}</span>
          <span>{{ item.expectation }}</span>
        </li>
      </ul>
      <button type="button" :disabled="probeBusy" @click="startProbe">{{ t('probeStart') }}</button>
      <table v-if="probeRuns.length">
        <thead>
          <tr>
            <th>{{ t('runId') }}</th>
            <th>{{ t('runStatus') }}</th>
            <th>{{ t('runTotal') }}</th>
            <th>{{ t('runPassed') }}</th>
            <th>{{ t('runFailed') }}</th>
            <th>{{ t('runErrors') }}</th>
            <th>{{ t('startedAt') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="run in probeRuns" :key="run.id">
            <td><code>{{ run.id }}</code></td>
            <td>{{ run.status }}</td>
            <td>{{ run.total }}</td>
            <td>{{ run.passed }}</td>
            <td>{{ run.failed }}</td>
            <td>{{ run.errors }}</td>
            <td>{{ run.started_at }}</td>
          </tr>
        </tbody>
      </table>
      <p v-else>{{ t('noRuns') }}</p>
    </section>
  </div>
</template>

<style scoped>
.armor-dashboard {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.armor-card {
  border: 1px solid #30363d;
  border-radius: 8px;
  padding: 12px 16px;
}
.armor-card h3 {
  margin: 0 0 8px;
}
.armor-card table {
  width: 100%;
  border-collapse: collapse;
}
.armor-card th,
.armor-card td {
  text-align: left;
  padding: 4px 8px;
  border-bottom: 1px solid #21262d;
}
.armor-card label {
  display: block;
  margin-bottom: 8px;
}
.armor-card input[type='text'],
.armor-card textarea,
.armor-card select {
  display: block;
  width: 100%;
  margin-top: 4px;
  background: #0d1117;
  color: #e6edf3;
  border: 1px solid #30363d;
  border-radius: 6px;
  padding: 6px 8px;
}
.armor-actions {
  display: flex;
  gap: 8px;
}
.armor-versions,
.armor-kit {
  list-style: none;
  margin: 8px 0;
  padding: 0;
}
.armor-versions li,
.armor-kit li {
  display: flex;
  gap: 12px;
  padding: 2px 0;
}
.armor-verdict {
  font-weight: 600;
}
.armor-message {
  color: #7ee787;
}
</style>
