// Thin helpers over the host plugin SDK globals and admin auth surface.
// __TR_PLUGIN_SDK__ and __TR_VUE__ are injected by the host page.
type JsonDoc = Record<string, unknown>;

interface SdkGlobal {
  apiBase: string;
  getAdminToken: () => string | null;
}

interface MountContext {
  selector: string;
}

declare const __TR_PLUGIN_SDK__: SdkGlobal & { mountRoot?: (context?: MountContext) => HTMLElement };

export function usePluginStore(): { apiBase: string } {
  return { apiBase: __TR_PLUGIN_SDK__.apiBase };
}

export function usePluginI18n<T extends Record<string, string>>(dicts: { en: T; zh: T }): T {
  const locale = document.documentElement.lang?.startsWith('zh') ? 'zh' : 'en';
  return dicts[locale];
}

export function useAdminHeaders(): Record<string, string> {
  const token = __TR_PLUGIN_SDK__.getAdminToken();
  return token ? { Authorization: `Bearer ${token}` } : {};
}

export async function fetchJson<T>(url: string, init: RequestInit = {}): Promise<T> {
  const response = await fetch(url, {
    ...init,
    headers: { ...useAdminHeaders(), ...(init.headers as Record<string, string> | undefined) },
  });
  if (!response.ok) {
    throw new Error(`${init.method ?? 'GET'} ${url}: HTTP ${response.status}`);
  }
  return (await response.json()) as T;
}

export function createSdkBridge(): { mountRoot: () => HTMLElement } {
  return {
    mountRoot: () => {
      if (typeof __TR_PLUGIN_SDK__.mountRoot === 'function') {
        return __TR_PLUGIN_SDK__.mountRoot();
      }
      // Fallback for manual preview builds outside the host.
      const fallback = document.createElement('div');
      document.body.appendChild(fallback);
      return fallback;
    },
  };
}

export type { JsonDoc };
