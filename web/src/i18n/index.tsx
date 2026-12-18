import React, { createContext, useCallback, useContext, useEffect, useState } from 'react';
import enDict from '../../../internal/i18n/locales/en.json';
import ptBRDict from '../../../internal/i18n/locales/pt-BR.json';
import { api } from '../api';

export interface LocaleOption {
  code: string;
  name: string;
  custom: boolean;
}

interface I18nContextValue {
  lang: string;
  localesDir: string;
  available: LocaleOption[];
  t: (key: string, vars?: Record<string, string | number>) => string;
  setLang: (next: string) => Promise<void>;
  refreshLocales: () => Promise<void>;
}

const BUILTIN_DICTS: Record<string, Record<string, string>> = {
  en: enDict,
  'pt-BR': ptBRDict,
};

const DEFAULT_AVAILABLE: LocaleOption[] = [
  { code: 'pt-BR', name: 'Português (Brasil)', custom: false },
  { code: 'en', name: 'English', custom: false },
];

const I18nContext = createContext<I18nContextValue>({
  lang: 'pt-BR',
  localesDir: '',
  available: DEFAULT_AVAILABLE,
  t: (k) => ptBRDict[k as keyof typeof ptBRDict] || enDict[k as keyof typeof enDict] || k,
  setLang: async () => {},
  refreshLocales: async () => {},
});

export const I18nProvider: React.FC<{ initialLang?: string; children: React.ReactNode }> = ({
  initialLang,
  children,
}) => {
  const [lang, setLangState] = useState<string>(() => {
    const saved = localStorage.getItem('codeway_lang');
    if (saved) return saved;
    if (initialLang) return initialLang;
    return navigator.language.toLowerCase().startsWith('pt') ? 'pt-BR' : 'en';
  });
  const [localesDir, setLocalesDir] = useState('');
  const [available, setAvailable] = useState<LocaleOption[]>(DEFAULT_AVAILABLE);
  const [messages, setMessages] = useState<Record<string, string>>(
    () => BUILTIN_DICTS[lang] || enDict,
  );

  const loadLocale = useCallback(async (targetLang?: string) => {
    try {
      const res = await api.getI18n(targetLang);
      setLangState(res.language);
      setLocalesDir(res.localesDir || '');
      if (res.available && res.available.length > 0) setAvailable(res.available);
      if (res.messages) setMessages(res.messages);
      localStorage.setItem('codeway_lang', res.language);
    } catch {
      const norm = targetLang || lang;
      setMessages(BUILTIN_DICTS[norm] || enDict);
    }
  }, [lang]);

  useEffect(() => {
    loadLocale(initialLang || localStorage.getItem('codeway_lang') || undefined);
  }, [initialLang]);

  const setLang = useCallback(
    async (next: string) => {
      localStorage.setItem('codeway_lang', next);
      await loadLocale(next);
    },
    [loadLocale],
  );

  const t = useCallback(
    (key: string, vars?: Record<string, string | number>) => {
      let msg = messages[key] || enDict[key as keyof typeof enDict] || key;
      if (vars) {
        for (const [k, v] of Object.entries(vars)) {
          msg = msg.replaceAll(`{${k}}`, String(v));
        }
      }
      return msg;
    },
    [messages],
  );

  return (
    <I18nContext.Provider
      value={{ lang, localesDir, available, t, setLang, refreshLocales: () => loadLocale(lang) }}
    >
      {children}
    </I18nContext.Provider>
  );
};

export const useI18n = () => useContext(I18nContext);
export const EN_TEMPLATE = enDict;
