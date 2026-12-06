// Plugin web entry: the host loads this bundle as a classic script and requires
// a synchronous page registration. definePlugin must run while document
// currentScript still points at the host-inserted element, so no awaits or
// dynamic imports may precede it. Pages are keyed by the manifest page id.
import Dashboard from './Dashboard.vue';

const sdk = (globalThis as { __TR_PLUGIN_SDK__?: { definePlugin?: (d: { pages: Record<string, unknown> }) => void } }).__TR_PLUGIN_SDK__;
if (!sdk || typeof sdk.definePlugin !== 'function') {
  throw new Error('Cery Armor: host plugin SDK global is missing');
}
sdk.definePlugin({ pages: { dashboard: Dashboard } });