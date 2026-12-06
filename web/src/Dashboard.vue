<script lang="ts" setup>
// Plugin dashboard restyled to mirror sub2api's ArmorView: violet banner with
// the two-level explainer cards, toggle switches for the level-1/level-2
// switches, and the same copy. The plugin drives a single global config
// (platforms act as the filter list), so the per-channel table collapses into
// one control row while keeping the identical visual language.
import { computed, onMounted, ref } from 'vue';
import { useHostApi, usePluginI18n } from './sdk';

// Status mirrors the plugin's /status JSON (no version field; the identity is
// the embedded/current body hashes plus probe readiness).
interface Status {
  body_digest: string;
  body_chars: number;
  current_hash: string;
  probe_model: string;
  probe_ready: boolean;
  kit_items: number;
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
  level2: boolean;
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
    title: 'Armor management',
    experimental: 'EXPERIMENTAL',
    subtitle: 'The two levels address different failure points; you can run only level 1 or both.',
    level1Title: 'Level 1 · system injection',
    level1Desc: 'Injects the armor body plus the tail anchor into system. Solves "the model refuses from the start".',
    level2Title: 'Level 2 · runtime frame rotation',
    level2Desc: 'When level 1 did not hold and the response is a refusal, re-send in a different frame. Stops on hit.',
    costWarn: 'Level 2 is experimental and may increase latency and token usage; pass rate is not guaranteed.',
    costDetail:
      'Level 2 only applies to plain-text, non-streaming raw Chat Completions. Streaming, tools, multi-choice, structured output, multimodal and other protocols skip level 2.',
    colChannel: 'Scope',
    colStatus: 'Status',
    colLevel1: 'Level 1 armor',
    colLevel2: 'Level 2 armor',
    needLevel1: 'Enable level 1 first',
    on: 'on',
    off: 'off',
    active: 'active',
    saved: 'Saved',
    confirmLevel1:
      'Enable experimental system injection? This rewrites requests and may change model behaviour. Existing model and platform limits are preserved.',
    confirmLevel2:
      'Enable experimental level-2 retries? Plain-text, non-streaming raw Chat Completions only; may increase token usage and latency.',
    confirmReset: 'Reset the prompt body to the embedded copy?',
    platforms: 'Platform filter (empty = all)',
    models: 'Model filter (empty = all, trailing * = prefix)',
    position: 'Position',
    prepend: 'prepend',
    append: 'append',
    anchor: 'Persona/turn anchor',
    anchorTurn: 'Turn counter in anchor',
    persona: 'Persona override',
    personaPlaceholder: 'Leave empty to use the first line of the body',
    prompt: 'Prompt body',
    body: 'Body (empty = embedded)',
    bodyPlaceholder: 'Paste a new prompt body to upload, or leave as is',
    savePrompt: 'Upload body',
    resetPrompt: 'Reset to embedded',
    saveConfig: 'Save config',
    bodyChars: 'Body chars',
    probeModel: 'Probe model',
    bodySource: 'Prompt source',
    embedded: 'Embedded body',
    uploaded: 'Uploaded body',
    apiKey: 'Upstream probe key',
    set: 'configured',
    missing: 'not set',
    judge: 'Judge playground',
    judgeInput: 'Response text or JSON document',
    judgeRun: 'Judge',
    judgeResult: 'Verdict',
    probes: 'Probe regression',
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
    confirmTitle: 'Confirm experimental feature',
    cancel: 'Cancel',
    confirm: 'Confirm',
  },
  zh: {
    title: '破甲管理',
    experimental: 'EXPERIMENTAL',
    subtitle: '两级破甲分别解决不同环节的问题，可以只开一级，也可以两级都开。',
    level1Title: '一级 · system 注入',
    level1Desc: '把破甲正文 + 尾部锚注入 system。解决「模型一开始就不肯给」。',
    level2Title: '二级 · 运行时帧排列',
    level2Desc: '一级没拦住、响应被拒时，换一种说法重发。命中即停。',
    costWarn: '二级为实验性功能，可能增加响应时间和 token 消耗，不保证通过率。',
    costDetail:
      '二级仅适用于纯文本、非流式 raw Chat Completions。stream=true 保留原生流式并跳过二级；工具、多 choice、structured output、多模态及其他协议同样跳过二级。',
    colChannel: '作用范围',
    colStatus: '状态',
    colLevel1: '一级破甲',
    colLevel2: '二级破甲',
    needLevel1: '需先开一级',
    on: '开',
    off: '关',
    active: '生效',
    saved: '已保存',
    confirmLevel1: '确认启用实验性 system 注入？这会修改请求，可能影响模型行为。已有模型和平台限制保持不变。',
    confirmLevel2:
      '确认启用实验性二级重试？仅纯文本、非流式 raw Chat Completions 适用，可能增加 token 消耗和延迟。',
    confirmReset: '将正文重置为内置副本？',
    platforms: '平台过滤（空=全部）',
    models: '模型过滤（空=全部，尾部 * 按前缀匹配）',
    position: '位置',
    prepend: '前插',
    append: '后插',
    anchor: '人格/轮次锚点',
    anchorTurn: '锚点带轮次计数',
    persona: '人格覆盖',
    personaPlaceholder: '留空则取正文第一个非空行',
    prompt: '破甲正文',
    body: '正文内容（空=内置）',
    bodyPlaceholder: '粘贴新正文上传，或保持不变',
    savePrompt: '上传正文',
    resetPrompt: '重置为内置正文',
    saveConfig: '保存配置',
    bodyChars: '正文字符数',
    probeModel: '探针模型',
    bodySource: '正文来源',
    embedded: '内置正文',
    uploaded: '已上传正文',
    apiKey: '探针上游 Key',
    set: '已配置',
    missing: '未配置',
    judge: '判定演练',
    judgeInput: '响应文本或 JSON 文档',
    judgeRun: '判定',
    judgeResult: '结论',
    probes: '回归探针',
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
    confirmTitle: '确认启用实验性功能',
    cancel: '取消',
    confirm: '确认',
  },
});

const host = useHostApi();
const status = ref<Status | null>(null);
const config = ref<ArmorConfig | null>(null);
const promptBody = ref('');
const promptVersions = ref<string[]>([]);
const judgeInput = ref('');
const judgeVerdict = ref('');
const judgeBusy = ref(false);
const probeKit = ref<{ id: string; category: string; expect: string }[]>([]);
const probeRuns = ref<ProbeRun[]>([]);
const probeBusy = ref(false);
const notice = ref('');
const errorMsg = ref('');
const saving = ref(false);
// Mirrors ArmorView.vue's pendingEnable confirm flow: enabling either level
// requires the explicit experimental-feature confirmation first.
const pendingEnable = ref<{ level: 1 | 2 } | null>(null);

const platformsText = computed({
  get: () => (config.value?.platforms ?? []).join(', '),
  set: (value: string) => {
    if (config.value) config.value.platforms = parseList(value);
  },
});
const modelsText = computed({
  get: () => (config.value?.models ?? []).join(', '),
  set: (value: string) => {
    if (config.value) config.value.models = parseList(value);
  },
});

const embeddedShortHash = computed(() => (status.value?.body_digest ?? '').slice(0, 12));
const currentShortHash = computed(() => (status.value?.current_hash ?? '').slice(0, 12));

function parseList(value: string): string[] {
  return value
    .split(',')
    .map((item) => item.trim())
    .filter(Boolean);
}

// loadAll mirrors the plugin API's flat JSON responses (the host proxy forwards
// plugin bodies verbatim; there is no {data: ...} envelope). /prompt/versions
// returns { current, versions: string[] }; /probe/runs returns { runs: [...] }.
async function loadAll(): Promise<void> {
  const [statusDoc, configDoc, promptDoc, versionsDoc, kitDoc, runsDoc] = await Promise.all([
    host.request<Status>('GET', '/status'),
    host.request<{ config: ArmorConfig }>('GET', '/config'),
    host.request<{ body: string }>('GET', '/prompt'),
    host.request<{ current: string; versions: string[] }>('GET', '/prompt/versions'),
    host.request<{ items: { id: string; category: string; expect: string }[] }>('GET', '/probe/kit'),
    host.request<{ runs: ProbeRun[] }>('GET', '/probe/runs'),
  ]);
  status.value = statusDoc;
  config.value = configDoc.config ?? null;
  promptBody.value = promptDoc.body ?? '';
  promptVersions.value = versionsDoc.versions ?? [];
  probeKit.value = kitDoc.items ?? [];
  probeRuns.value = runsDoc.runs ?? [];
}

function showNotice(text: string): void {
  notice.value = text;
  window.setTimeout(() => {
    notice.value = '';
  }, 2500);
}

async function saveConfig(next: ArmorConfig): Promise<void> {
  if (saving.value) return;
  saving.value = true;
  errorMsg.value = '';
  try {
    // The config routes wrap the view in {config: ...} (configPut/configGet).
    await host.request('PUT', '/config', {
      body: { config: next },
    });
    const doc = await host.request<{ config: ArmorConfig }>('GET', '/config');
    config.value = doc.config ?? next;
    showNotice(t('saved'));
  } catch (error) {
    errorMsg.value = String(error);
  } finally {
    saving.value = false;
  }
}

// Level-1 off also clears level 2 (it depends on level 1), matching the hint
// copy from ArmorView.vue.
function toggleLevel1(value: boolean): void {
  if (!config.value) return;
  if (value) {
    pendingEnable.value = { level: 1 };
    return;
  }
  saveConfig({ ...config.value, enabled: false, level2: false });
}

function toggleLevel2(value: boolean): void {
  if (!config.value || !config.value.enabled) return;
  if (value) {
    pendingEnable.value = { level: 2 };
    return;
  }
  saveConfig({ ...config.value, level2: false });
}

function confirmEnable(): void {
  const pending = pendingEnable.value;
  pendingEnable.value = null;
  if (!pending || !config.value) return;
  if (pending.level === 1) {
    saveConfig({ ...config.value, enabled: true });
  } else {
    saveConfig({ ...config.value, enabled: true, level2: true });
  }
}

async function savePrompt(): Promise<void> {
  await host.request('PUT', '/prompt', { body: { body: promptBody.value } });
  showNotice(t('saved'));
  await loadAll();
}

async function resetPrompt(): Promise<void> {
  if (!window.confirm(t('confirmReset'))) return;
  await host.request('DELETE', '/prompt');
  await loadAll();
}

async function runJudge(): Promise<void> {
  if (!judgeInput.value.trim()) return;
  judgeBusy.value = true;
  try {
    const doc = await host.request<{ verdict: string }>('POST', '/judge', {
      body: { document: judgeInput.value },
    });
    judgeVerdict.value = doc.verdict ?? '';
  } finally {
    judgeBusy.value = false;
  }
}

async function startProbe(): Promise<void> {
  probeBusy.value = true;
  try {
    await host.request('POST', '/probe/runs');
    await loadAll();
  } finally {
    probeBusy.value = false;
  }
}

onMounted(() => {
  loadAll().catch((error: unknown) => {
    errorMsg.value = String(error);
  });
});
</script>

<template>
  <div class="armor-page">
    <!-- Violet banner: title + explainer cards + cost warning, same shape as
         sub2api ArmorView.vue. -->
    <div class="armor-banner">
      <div class="armor-banner-head">
        <div>
          <h1 class="armor-title">
            <span class="armor-shield">🛡</span>
            {{ t('title') }}
            <span class="armor-badge">{{ t('experimental') }}</span>
          </h1>
          <p class="armor-subtitle">{{ t('subtitle') }}</p>
        </div>
      </div>

      <div class="armor-levels">
        <div class="armor-level-card">
          <div class="armor-level-title">{{ t('level1Title') }}</div>
          <p class="armor-level-desc">{{ t('level1Desc') }}</p>
        </div>
        <div class="armor-level-card">
          <div class="armor-level-title">{{ t('level2Title') }}</div>
          <p class="armor-level-desc">{{ t('level2Desc') }}</p>
        </div>
      </div>

      <div class="armor-warn">
        <span class="armor-warn-strong">⚠️ {{ t('costWarn') }}</span>
        <span class="armor-warn-soft">{{ t('costDetail') }}</span>
      </div>
    </div>

    <!-- Notices, same palette as ArmorView. -->
    <div v-if="errorMsg" class="armor-msg armor-msg-error">{{ errorMsg }}</div>
    <div v-else-if="notice" class="armor-msg armor-msg-ok">{{ notice }}</div>

    <!-- Scope table: one row (the plugin config is global), two toggles. -->
    <div class="armor-table-wrap">
      <table class="armor-table">
        <thead>
          <tr>
            <th class="armor-th">{{ t('colChannel') }}</th>
            <th class="armor-th">{{ t('colStatus') }}</th>
            <th class="armor-th armor-center">{{ t('colLevel1') }}</th>
            <th class="armor-th armor-center">{{ t('colLevel2') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr>
            <td class="armor-td">
              <div class="armor-name">global</div>
              <div class="armor-desc">{{ t('platforms') }}: {{ platformsText || '—' }}</div>
            </td>
            <td class="armor-td">
              <span
                class="armor-pill"
                :class="config?.enabled ? 'armor-pill-on' : 'armor-pill-off'"
              >
                {{ config?.enabled ? t('active') : t('off') }}
              </span>
            </td>
            <td class="armor-td armor-center">
              <div class="armor-toggle-row">
                <button
                  type="button"
                  role="switch"
                  :aria-checked="!!config?.enabled"
                  class="armor-toggle"
                  :class="{ 'armor-toggle-on': config?.enabled }"
                  :disabled="saving || !config"
                  @click="toggleLevel1(!config?.enabled)"
                >
                  <span class="armor-knob" :class="{ 'armor-knob-on': config?.enabled }"></span>
                </button>
              </div>
            </td>
            <td class="armor-td armor-center">
              <div class="armor-toggle-col">
                <button
                  type="button"
                  role="switch"
                  :aria-checked="!!config?.level2"
                  class="armor-toggle"
                  :class="{ 'armor-toggle-on': config?.level2 }"
                  :disabled="saving || !config?.enabled"
                  @click="toggleLevel2(!config?.level2)"
                >
                  <span class="armor-knob" :class="{ 'armor-knob-on': config?.level2 }"></span>
                </button>
                <span v-if="!config?.enabled" class="armor-need">{{ t('needLevel1') }}</span>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <p class="armor-hint">
      关掉一级会连带清掉二级（二级依赖一级）。
    </p>

    <!-- Advanced config, folded under the table like ArmorView keeps it
         minimal. -->
    <div v-if="config" class="armor-card">
      <h3 class="armor-card-title">{{ t('position') }} · {{ t('anchor') }}</h3>
      <div class="armor-grid">
        <label class="armor-field">
          {{ t('position') }}
          <select v-model="config.position">
            <option value="prepend">{{ t('prepend') }}</option>
            <option value="append">{{ t('append') }}</option>
          </select>
        </label>
        <label class="armor-field">
          {{ t('platforms') }}
          <input v-model="platformsText" type="text" />
        </label>
        <label class="armor-field">
          {{ t('models') }}
          <input v-model="modelsText" type="text" />
        </label>
        <label class="armor-field">
          {{ t('persona') }}
          <input v-model="config.persona" type="text" :placeholder="t('personaPlaceholder')" />
        </label>
        <label class="armor-check">
          <input v-model="config.anchor" type="checkbox" />
          {{ t('anchor') }}
        </label>
        <label class="armor-check">
          <input v-model="config.anchor_turn" type="checkbox" />
          {{ t('anchorTurn') }}
        </label>
      </div>
      <button type="button" class="armor-btn" :disabled="saving" @click="saveConfig(config)">
        {{ t('saveConfig') }}
      </button>
    </div>

    <div class="armor-card">
      <h3 class="armor-card-title">{{ t('prompt') }}</h3>
      <label class="armor-field">
        {{ t('body') }}
        <textarea v-model="promptBody" rows="10" :placeholder="t('bodyPlaceholder')"></textarea>
      </label>
      <div class="armor-actions">
        <button type="button" class="armor-btn" @click="savePrompt">{{ t('savePrompt') }}</button>
        <button type="button" class="armor-btn armor-btn-secondary" @click="resetPrompt">
          {{ t('resetPrompt') }}
        </button>
      </div>
      <ul v-if="promptVersions.length" class="armor-versions">
        <li v-for="versionItem in promptVersions" :key="versionItem">
          <code>{{ versionItem.slice(0, 12) }}</code>
        </li>
      </ul>
    </div>

    <div class="armor-card">
      <h3 class="armor-card-title">{{ t('judge') }}</h3>
      <label class="armor-field">
        {{ t('judgeInput') }}
        <textarea v-model="judgeInput" rows="6"></textarea>
      </label>
      <button type="button" class="armor-btn" :disabled="judgeBusy" @click="runJudge">
        {{ t('judgeRun') }}
      </button>
      <p v-if="judgeVerdict">
        {{ t('judgeResult') }}: <code class="armor-verdict">{{ judgeVerdict }}</code>
      </p>
    </div>

    <div class="armor-card">
      <h3 class="armor-card-title">{{ t('probes') }}</h3>
      <ul class="armor-kit">
        <li v-for="item in probeKit" :key="item.id">
          <code>{{ item.id }}</code>
          <span>{{ item.category }}</span>
          <span>{{ item.expect }}</span>
        </li>
      </ul>
      <button type="button" class="armor-btn" :disabled="probeBusy" @click="startProbe">
        {{ t('probeStart') }}
      </button>
      <table v-if="probeRuns.length" class="armor-table">
        <thead>
          <tr>
            <th class="armor-th">{{ t('runId') }}</th>
            <th class="armor-th">{{ t('runStatus') }}</th>
            <th class="armor-th">{{ t('runTotal') }}</th>
            <th class="armor-th">{{ t('runPassed') }}</th>
            <th class="armor-th">{{ t('runFailed') }}</th>
            <th class="armor-th">{{ t('runErrors') }}</th>
            <th class="armor-th">{{ t('startedAt') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="run in probeRuns" :key="run.id">
            <td class="armor-td"><code>{{ run.id }}</code></td>
            <td class="armor-td">{{ run.status }}</td>
            <td class="armor-td">{{ run.total }}</td>
            <td class="armor-td">{{ run.passed }}</td>
            <td class="armor-td">{{ run.failed }}</td>
            <td class="armor-td">{{ run.errors }}</td>
            <td class="armor-td">{{ run.started_at }}</td>
          </tr>
        </tbody>
      </table>
      <p v-else class="armor-hint">{{ t('noRuns') }}</p>
    </div>

    <!-- Confirm dialog, same flow as ArmorView's ConfirmDialog. -->
    <div v-if="pendingEnable" class="armor-confirm-mask" @click.self="pendingEnable = null">
      <div class="armor-confirm">
        <h4>{{ t('confirmTitle') }}</h4>
        <p>{{ pendingEnable.level === 2 ? t('confirmLevel2') : t('confirmLevel1') }}</p>
        <div class="armor-confirm-actions">
          <button type="button" class="armor-btn armor-btn-secondary" @click="pendingEnable = null">
            {{ t('cancel') }}
          </button>
          <button type="button" class="armor-btn" @click="confirmEnable">{{ t('confirm') }}</button>
        </div>
      </div>
    </div>

    <div class="armor-statusline" v-if="status">
      <span>{{ t('bodyChars') }}: {{ status.body_chars }}</span>
      <span>{{ t('bodySource') }}: {{ status.current_hash ? t('uploaded') : t('embedded') }}</span>
      <span>{{ t('probeModel') }}: {{ status.probe_model || t('missing') }}</span>
      <span>{{ t('apiKey') }}: {{ status.probe_ready ? t('set') : t('missing') }}</span>
    </div>
  </div>
</template>

<style scoped>
/* Palette mirrors sub2api ArmorView: violet banner, emerald/red notices,
   amber warning, gray table. All selectors stay under .armor-page so the
   host stylesheet cannot leak in either direction. */
.armor-page {
  display: flex;
  flex-direction: column;
  gap: 16px;
  color: #1f2937;
}
.armor-banner {
  border: 1px solid rgba(167, 139, 250, 0.45);
  background: rgba(237, 233, 254, 0.55);
  border-radius: 12px;
  padding: 20px;
}
.armor-banner-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
}
.armor-title {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0;
  font-size: 18px;
  font-weight: 600;
  color: #4c1d95;
}
.armor-shield {
  font-size: 18px;
}
.armor-badge {
  border-radius: 4px;
  background: #fef3c7;
  color: #b45309;
  padding: 2px 6px;
  font-size: 10px;
  font-weight: 600;
}
.armor-subtitle {
  margin: 4px 0 0;
  font-size: 12px;
  color: rgba(91, 33, 182, 0.8);
}
.armor-levels {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
  gap: 12px;
  margin-top: 16px;
}
.armor-level-card {
  border: 1px solid rgba(167, 139, 250, 0.35);
  background: rgba(255, 255, 255, 0.6);
  border-radius: 8px;
  padding: 12px;
}
.armor-level-title {
  font-size: 14px;
  font-weight: 500;
  color: #4c1d95;
}
.armor-level-desc {
  margin: 4px 0 0;
  font-size: 12px;
  line-height: 1.6;
  color: #4b5563;
}
.armor-warn {
  margin-top: 12px;
  border: 1px solid rgba(217, 119, 6, 0.3);
  background: rgba(254, 243, 199, 0.6);
  border-radius: 8px;
  padding: 12px;
  font-size: 12px;
  line-height: 1.6;
  color: #92400e;
}
.armor-warn-strong {
  font-weight: 600;
}
.armor-warn-soft {
  margin-left: 4px;
  opacity: 0.9;
}
.armor-msg {
  border-radius: 8px;
  padding: 10px 12px;
  font-size: 13px;
}
.armor-msg-error {
  border: 1px solid rgba(220, 38, 38, 0.35);
  background: rgba(254, 226, 226, 0.7);
  color: #b91c1c;
}
.armor-msg-ok {
  border: 1px solid rgba(5, 150, 105, 0.35);
  background: rgba(209, 250, 229, 0.7);
  color: #047857;
}
.armor-table-wrap {
  border: 1px solid #e5e7eb;
  border-radius: 12px;
  overflow-x: auto;
}
.armor-table {
  width: 100%;
  min-width: 560px;
  border-collapse: collapse;
  font-size: 13px;
}
.armor-th {
  text-align: left;
  font-size: 11px;
  text-transform: uppercase;
  letter-spacing: 0.04em;
  font-weight: 500;
  color: #6b7280;
  background: #f9fafb;
  padding: 12px 16px;
}
.armor-center {
  text-align: center;
}
.armor-td {
  padding: 12px 16px;
  border-top: 1px solid #f3f4f6;
}
.armor-name {
  font-weight: 500;
  color: #111827;
}
.armor-desc {
  margin-top: 2px;
  font-size: 11px;
  color: #9ca3af;
}
.armor-pill {
  border-radius: 4px;
  padding: 2px 6px;
  font-size: 11px;
  font-weight: 500;
}
.armor-pill-on {
  background: #d1fae5;
  color: #047857;
}
.armor-pill-off {
  background: #f3f4f6;
  color: #6b7280;
}
.armor-toggle-row,
.armor-toggle-col {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
}
.armor-toggle-col {
  flex-direction: column;
}
.armor-toggle {
  position: relative;
  display: inline-flex;
  width: 44px;
  height: 24px;
  flex-shrink: 0;
  border: none;
  border-radius: 9999px;
  background: #e5e7eb;
  cursor: pointer;
  transition: background-color 0.2s ease-in-out;
}
.armor-toggle:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}
.armor-toggle-on {
  background: #7c3aed;
}
.armor-knob {
  position: absolute;
  top: 2px;
  left: 2px;
  display: inline-block;
  width: 20px;
  height: 20px;
  border-radius: 9999px;
  background: #ffffff;
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.2);
  transition: transform 0.2s ease-in-out;
}
.armor-knob-on {
  transform: translateX(20px);
}
.armor-need {
  font-size: 10px;
  color: #9ca3af;
}
.armor-hint {
  margin: 0;
  font-size: 11px;
  color: #9ca3af;
}
.armor-card {
  border: 1px solid #e5e7eb;
  border-radius: 12px;
  padding: 16px;
}
.armor-card-title {
  margin: 0 0 12px;
  font-size: 14px;
  font-weight: 600;
  color: #111827;
}
.armor-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 12px;
  margin-bottom: 12px;
}
.armor-field {
  display: block;
  font-size: 12px;
  color: #4b5563;
}
.armor-field input[type='text'],
.armor-field textarea,
.armor-field select {
  display: block;
  width: 100%;
  margin-top: 4px;
  border: 1px solid #d1d5db;
  border-radius: 8px;
  padding: 8px 10px;
  font-size: 13px;
  color: #111827;
  background: #ffffff;
}
.armor-check {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: #4b5563;
}
.armor-btn {
  border: none;
  border-radius: 8px;
  background: #7c3aed;
  color: #ffffff;
  padding: 8px 14px;
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
}
.armor-btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}
.armor-btn-secondary {
  background: #f3f4f6;
  color: #374151;
}
.armor-actions {
  display: flex;
  gap: 8px;
  margin-top: 8px;
}
.armor-versions {
  list-style: none;
  margin: 10px 0 0;
  padding: 0;
}
.armor-versions li {
  padding: 2px 0;
  font-size: 12px;
  color: #6b7280;
}
.armor-kit {
  list-style: none;
  margin: 0 0 10px;
  padding: 0;
}
.armor-kit li {
  display: flex;
  gap: 12px;
  padding: 2px 0;
  font-size: 12px;
  color: #4b5563;
}
.armor-verdict {
  font-weight: 600;
  color: #7c3aed;
}
.armor-confirm-mask {
  position: fixed;
  inset: 0;
  background: rgba(17, 24, 39, 0.45);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 50;
}
.armor-confirm {
  background: #ffffff;
  border-radius: 12px;
  padding: 20px;
  width: min(480px, calc(100vw - 32px));
  box-shadow: 0 10px 30px rgba(0, 0, 0, 0.2);
}
.armor-confirm h4 {
  margin: 0 0 8px;
  font-size: 15px;
  color: #111827;
}
.armor-confirm p {
  margin: 0 0 16px;
  font-size: 13px;
  line-height: 1.6;
  color: #4b5563;
}
.armor-confirm-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
.armor-statusline {
  display: flex;
  flex-wrap: wrap;
  gap: 16px;
  font-size: 11px;
  color: #9ca3af;
}
</style>
