// Thin wrappers over the host plugin SDK global (__TR_PLUGIN_SDK__).
// useHost must be called inside component setup so Vue's injection context is
// available; all requests travel through HostApi.request (plugin-relative,
// host-authenticated). The translator follows the reactive host locale, so the
// dictionary re-resolves on every call instead of being captured once at setup.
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

export type Translator = (key: string, params?: Record<string, string | number>) => string;

// usePluginI18n resolves one dictionary against the current locale and returns a
// callable translator, matching the host SDK's useMessages contract. Dictionaries
// map keys to plain strings; parameter replacement is textual and HTML-neutral.
export function usePluginI18n<T extends Record<string, string>>(dicts: {
  en: T;
  zh: T;
}): Translator {
  const host = useHostApi();
  return (key, params = {}) => {
    const locale = host.locale.value ?? '';
    const base = locale.split('-')[0] ?? '';
    const dictionary = dicts[locale as keyof typeof dicts] ?? dicts[base as keyof typeof dicts] ?? dicts.en;
    const message = dictionary[key] ?? key;
    return message.replace(/\{(\w+)\}/g, (match, name: string) =>
      Object.prototype.hasOwnProperty.call(params, name) ? String(params[name]) : match,
    );
  };
}

export type { JsonDoc };
