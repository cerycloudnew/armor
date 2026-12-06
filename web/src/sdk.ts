// Thin wrappers over the host plugin SDK global (__TR_PLUGIN_SDK__).
// useHost must be called inside component setup so Vue's injection context is
// available; all requests travel through HostApi.request (plugin-relative,
// host-authenticated). i18n follows the reactive host locale.
type JsonDoc = Record<string, unknown>;

interface HostApiLike {
  readonly locale: { value: string };
  request<T = unknown>(method: string, path: string, options?: { body?: unknown }): Promise<T>;
}

declare const __TR_PLUGIN_SDK__: { useHost?: () => HostApiLike };

export function useHostApi(): HostApiLike {
  if (typeof __TR_PLUGIN_SDK__?.useHost !== 'function') {
    throw new Error('Cery Armor: host plugin SDK global is missing');
  }
  return __TR_PLUGIN_SDK__.useHost();
}

export function usePluginI18n<T extends Record<string, string>>(dicts: { en: T; zh: T }): T {
  const locale = useHostApi().locale.value ?? '';
  const base = locale.split('-')[0] ?? 'en';
  if (base in dicts) return dicts[base as keyof typeof dicts];
  if (locale in dicts) return dicts[locale as keyof typeof dicts];
  return dicts.en;
}

export type { JsonDoc };