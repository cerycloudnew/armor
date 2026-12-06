// Plugin web entry: the host loads this bundle as a classic script and requires
// a synchronous page registration. definePlugin must run while document
// currentScript still points at the host-inserted element, so no awaits or
// dynamic imports may precede it. Pages are keyed by the manifest page id.
import Dashboard from './Dashboard.vue';

interface VueRuntime {
  unref?: unknown;
  [key: string]: unknown;
}

interface PluginSdk {
  definePlugin?: (definition: { pages: Record<string, unknown> }) => void;
}

// padVueRuntime restores reactivity helpers that older host builds may omit from
// the shared __TR_VUE__ global. Compiled page templates call unref on every
// setup return, so a missing export crashes rendering with
// "e.unref(...) is not a function" before any plugin code can explain itself.
// The pad duck-types refs (__v_isRef marker) exactly like Vue's own unref and
// installs itself only when the helper is absent, so current hosts keep their
// native implementation untouched.
function padVueRuntime(vue: VueRuntime): void {
  if (typeof vue.unref === 'function') return;
  const isRef = (value: unknown): boolean =>
    value !== null && typeof value === 'object' && (value as { __v_isRef?: boolean }).__v_isRef === true;
  Object.defineProperty(vue, 'unref', {
    value: (value: unknown): unknown => (isRef(value) ? (value as { value: unknown }).value : value),
    writable: true,
    configurable: true,
  });
}

const vue = (globalThis as { __TR_VUE__?: VueRuntime }).__TR_VUE__;
if (vue) padVueRuntime(vue);

const sdk = (globalThis as { __TR_PLUGIN_SDK__?: PluginSdk }).__TR_PLUGIN_SDK__;
if (!sdk || typeof sdk.definePlugin !== 'function') {
  throw new Error('Cery Armor: host plugin SDK global is missing');
}
sdk.definePlugin({ pages: { dashboard: Dashboard } });
