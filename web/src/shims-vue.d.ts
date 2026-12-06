// Allow SFC imports under the plain tsc/vue-tsc toolchain without vue-tsc's
// generated shims; declare the minimum surface used by the host loader.
declare module '*.vue' {
  import type { DefineComponent } from 'vue';
  const component: DefineComponent<Record<string, unknown>, Record<string, unknown>, unknown>;
  export default component;
}