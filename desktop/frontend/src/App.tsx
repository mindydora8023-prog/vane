import React, { useEffect, useState } from 'react';
import { backend, onBackendEvent, type DaemonStatePayload } from './bridge';
import { ActiveConnCountLeaf, Segmented, VaneLogo } from './components/Primitives';
import { YamlDrawer } from './components/YamlDrawer';
import { ConfigPage } from './pages/ConfigPage';
import { ConnectionsPage } from './pages/ConnectionsPage';
import { ProxyPage } from './pages/ProxyPage';
import type {
  EffectiveTheme,
  RoutingMode,
  SnapshotView,
  TabKey,
  TakeoverMethod,
  ThemePref,
  UWPStatus,
  WindowsServiceStatus,
} from './types';

function resolveInitialTab(): TabKey {
  const q = new URLSearchParams(window.location.search).get('tab');
  if (q === 'connections' || q === 'config') return q;
  return 'proxy';
}

function readInitialEffectiveTheme(): EffectiveTheme {
  const q = new URLSearchParams(window.location.search).get('theme');
  if (q === 'dark' || q === 'light') return q;
  return document.documentElement.dataset.theme === 'dark' ? 'dark' : 'light';
}

function persistThemePreference(pref: ThemePref, effective: EffectiveTheme): void {
  try {
    localStorage.setItem('vane-theme', pref === 'system' ? effective : pref);
  } catch {
    // Ignore storage write errors in restricted WebView contexts
  }
}

export const App: React.FC = () => {
  const [activeTab, setActiveTab] = useState<TabKey>(resolveInitialTab);
  const [connected, setConnected] = useState<boolean>(false);
  const [pipeName, setPipeName] = useState<string>('\\\\.\\pipe\\vane');
  const [daemonError, setDaemonError] = useState<string>('');
  const [reconnecting, setReconnecting] = useState<boolean>(false);

  const [themePref, setThemePref] = useState<ThemePref>('system');
  const [effectiveTheme, setEffectiveTheme] = useState<EffectiveTheme>(readInitialEffectiveTheme);
  const [autoStart, setAutoStart] = useState<boolean>(false);
  const [uwp, setUwp] = useState<UWPStatus>({ supported: true, total: 0, exempted: 0 });
  const [serviceStatus, setServiceStatus] = useState<WindowsServiceStatus | undefined>(undefined);
  const [snapshot, setSnapshot] = useState<SnapshotView | undefined>(undefined);

  const [yamlOpen, setYamlOpen] = useState<boolean>(() =>
    new URLSearchParams(window.location.search).get('drawer') === 'yaml',
  );
  const [windowFocused, setWindowFocused] = useState<boolean>(true);
  const [toast, setToast] = useState<{ msg: string; isError: boolean } | null>(null);

  useEffect(() => {
    const onFocus = () => setWindowFocused(true);
    const onBlur = () => setWindowFocused(false);
    window.addEventListener('focus', onFocus);
    window.addEventListener('blur', onBlur);
    return () => {
      window.removeEventListener('focus', onFocus);
      window.removeEventListener('blur', onBlur);
    };
  }, []);

  const showToast = (msg: string, isError = false) => {
    setToast({ msg, isError });
  };

  useEffect(() => {
    if (!toast) return;
    const t = window.setTimeout(() => setToast(null), 3200);
    return () => window.clearTimeout(t);
  }, [toast]);

  // Synchronize <html data-theme="..."> & localStorage immediately on theme change
  useEffect(() => {
    document.documentElement.setAttribute('data-theme', effectiveTheme);
    persistThemePreference(themePref, effectiveTheme);
  }, [themePref, effectiveTheme]);

  // Zero-loading-screen bootstrap & backend real-time stream subscriptions
  useEffect(() => {
    let mounted = true;
    void backend.getBootstrapState().then((boot) => {
      if (!mounted) return;
      setConnected(boot.connected);
      setPipeName(boot.pipeName);
      setDaemonError(boot.daemonError || '');
      setThemePref(boot.themePref);
      const urlTheme = new URLSearchParams(window.location.search).get('theme');
      const nextEff: EffectiveTheme =
        urlTheme === 'dark' ? 'dark' : urlTheme === 'light' ? 'light' : boot.effectiveTheme;
      setEffectiveTheme(nextEff);
      persistThemePreference(boot.themePref, nextEff);
      setAutoStart(boot.autoStart);
      setUwp(boot.uwp);
      if (boot.service) {
        setServiceStatus(boot.service);
      } else {
        void backend
          .getWindowsServiceStatus()
          .then((st) => {
            if (mounted) setServiceStatus(st);
          })
          .catch(() => {});
      }
      if (boot.snapshot) {
        setSnapshot(boot.snapshot);
      }
    });

    const offSnap = onBackendEvent<SnapshotView>('vane:snapshot', (snap) => {
      if (!mounted || !snap) return;
      setSnapshot(snap);
      setConnected(true);
      setDaemonError('');
    });

    const offDaemon = onBackendEvent<DaemonStatePayload>('vane:daemon', (st) => {
      if (!mounted || !st) return;
      setConnected(st.connected);
      if (st.pipeName) setPipeName(st.pipeName);
      setDaemonError(st.error || '');
    });

    const offTheme = onBackendEvent<{ themePref: ThemePref; effectiveTheme: EffectiveTheme }>(
      'vane:theme',
      (th) => {
        if (!mounted || !th) return;
        const nextEff: EffectiveTheme = th.effectiveTheme === 'dark' ? 'dark' : 'light';
        setThemePref(th.themePref);
        setEffectiveTheme(nextEff);
        persistThemePreference(th.themePref, nextEff);
      },
    );

    const offUwp = onBackendEvent<UWPStatus>('vane:uwp', (st) => {
      if (!mounted || !st) return;
      setUwp(st);
    });

    const offNotice = onBackendEvent<{ type: string; message: string }>('vane:notice', (n) => {
      if (!mounted || !n?.message) return;
      showToast(n.message, n.type === 'error');
    });

    return () => {
      mounted = false;
      offSnap();
      offDaemon();
      offTheme();
      offUwp();
      offNotice();
    };
  }, []);

  const takeoverEnabled = snapshot?.local.takeoverEnabled ?? false;

  const handleToggleTakeover = async (nextEnabled: boolean) => {
    if (!connected || !snapshot) return;
    const prev = structuredClone(snapshot);
    const optimistic = structuredClone(snapshot);
    optimistic.local.takeoverEnabled = nextEnabled;
    setSnapshot(optimistic);

    try {
      const updated = await backend.setTakeover(nextEnabled, '');
      setSnapshot(updated);
    } catch (err) {
      setSnapshot(prev);
      showToast(`切换总开关失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  const handleChangeMethod = async (nextMethod: TakeoverMethod) => {
    if (!connected || !snapshot) return;
    const prev = structuredClone(snapshot);
    const optimistic = structuredClone(snapshot);
    optimistic.local.takeoverMethod = nextMethod;
    setSnapshot(optimistic);

    try {
      const updated = await backend.setTakeover(takeoverEnabled, nextMethod);
      setSnapshot(updated);
    } catch (err) {
      setSnapshot(prev);
      showToast(`切换接管方式失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  const handleChangeMode = async (nextMode: RoutingMode) => {
    if (!connected || !snapshot) return;
    const prev = structuredClone(snapshot);
    const optimistic = structuredClone(snapshot);
    optimistic.local.mode = nextMode;
    setSnapshot(optimistic);

    try {
      const updated = await backend.setMode(nextMode);
      setSnapshot(updated);
    } catch (err) {
      setSnapshot(prev);
      showToast(`切换路由模式失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  const handleReconnect = async () => {
    setReconnecting(true);
    try {
      const boot = await backend.reconnectDaemon();
      setConnected(boot.connected);
      setDaemonError(boot.daemonError || '');
      if (boot.service) setServiceStatus(boot.service);
      if (boot.snapshot) setSnapshot(boot.snapshot);
      if (boot.connected) showToast('已重新连接至本地核心服务');
    } finally {
      setReconnecting(false);
    }
  };

  const handleThemeChange = async (pref: ThemePref) => {
    setThemePref(pref);
    try {
      const eff = await backend.setTheme(pref);
      setEffectiveTheme(eff);
      persistThemePreference(pref, eff);
    } catch (err) {
      showToast(`切换主题失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  const handleAutoStartChange = async (next: boolean) => {
    try {
      const state = await backend.setAutoStart(next);
      setAutoStart(state);
      showToast(state ? '已开启登录静默驻留托盘自启' : '已关闭登录自启');
    } catch (err) {
      showToast(`更新自启设置失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  const warnings = snapshot?.warnings ?? [];

  return (
    <div className="v-shell">
      {/* Seamless Frameless Apple Window Controls & Drag Strip (continuous Mica canvas, zero border) */}
      <div
        className="v-winbar"
        onDoubleClick={() => void backend.windowToggleMaximise()}
      >
        <div
          className={`v-traffic-lights ${windowFocused ? '' : 'is-unfocused'}`}
          onDoubleClick={(e) => e.stopPropagation()}
        >
          <button
            type="button"
            className="v-tl-btn v-tl-btn--close"
            title="隐藏至系统托盘"
            aria-label="隐藏至系统托盘"
            onClick={() => void backend.windowClose()}
          >
            <svg width="7" height="7" viewBox="0 0 8 8" fill="none" aria-hidden="true">
              <path
                d="M1.6 1.6L6.4 6.4M6.4 1.6L1.6 6.4"
                stroke="currentColor"
                strokeWidth="1.3"
                strokeLinecap="round"
              />
            </svg>
          </button>
          <button
            type="button"
            className="v-tl-btn v-tl-btn--min"
            title="最小化窗口"
            aria-label="最小化窗口"
            onClick={() => void backend.windowMinimise()}
          >
            <svg width="7" height="7" viewBox="0 0 8 8" fill="none" aria-hidden="true">
              <path
                d="M1.4 4H6.6"
                stroke="currentColor"
                strokeWidth="1.3"
                strokeLinecap="round"
              />
            </svg>
          </button>
          <button
            type="button"
            className="v-tl-btn v-tl-btn--max"
            title="最大化或还原窗口"
            aria-label="最大化或还原窗口"
            onClick={() => void backend.windowToggleMaximise()}
          >
            <svg width="7" height="7" viewBox="0 0 8 8" fill="none" aria-hidden="true">
              <path
                d="M4 1.5V6.5M1.5 4H6.5"
                stroke="currentColor"
                strokeWidth="1.3"
                strokeLinecap="round"
              />
            </svg>
          </button>
        </div>
      </div>

      {/* VaneUnifiedTopBar (1:1 MainActivity.kt INNER_PORTRAIT: 540px centered, 24px Brand Icon + 19px Bold Vane + 222px 34px Groove) */}
      <header className="v-topbar">
        <div className="v-topbar__inner">
          <div className="v-brand">
            <VaneLogo size={24} />
            <span className="v-brand__name">Vane</span>
          </div>

          <div className="v-topnav-wrap">
            <Segmented<TabKey>
              size="md"
              fullWidth
              ariaLabel="主视图导航"
              value={activeTab}
              onChange={setActiveTab}
              options={[
                { value: 'proxy', label: '代理' },
                {
                  value: 'connections',
                  label: '连接',
                  badge: <ActiveConnCountLeaf initialCount={snapshot?.traffic.activeConns ?? 0} />,
                },
                { value: 'config', label: '配置' },
              ]}
            />
          </div>
        </div>
      </header>

      {/* Soft borderless status banner only on daemon disconnect or active degradation warning */}
      {!connected && (
        <div className="v-banner-wrap">
          <div className="v-banner" role="status">
            <div className="v-banner__main">
              <span className="v-ellipsis">
                本地核心服务未连接 · 管道 <span className="mono">{pipeName}</span> 暂不可达
                {daemonError ? ` · ${daemonError}` : ''}
              </span>
            </div>
            <button
              type="button"
              className="v-text-btn"
              disabled={reconnecting}
              onClick={() => void handleReconnect()}
            >
              {reconnecting ? '连接中…' : '立即重连'}
            </button>
          </div>
        </div>
      )}

      {connected && warnings.length > 0 && (
        <div className="v-banner-wrap">
          <div className="v-banner" role="status">
            <div className="v-banner__main">
              <span className="v-ellipsis" title={warnings.join('；')}>
                容错提示 · {warnings[0]}
              </span>
            </div>
          </div>
        </div>
      )}

      {/* Active Page Workspace */}
      <main className="v-main">
        {activeTab === 'proxy' && (
          <ProxyPage
            snapshot={snapshot}
            connected={connected}
            onSnapshot={setSnapshot}
            onToggleTakeover={(next) => void handleToggleTakeover(next)}
            onChangeMethod={(m) => void handleChangeMethod(m)}
            onChangeMode={(m) => void handleChangeMode(m)}
            onOpenYaml={() => setYamlOpen(true)}
            onToast={showToast}
          />
        )}
        {activeTab === 'connections' && (
          <ConnectionsPage
            snapshot={snapshot}
            connected={connected}
            onSnapshot={setSnapshot}
            onToast={showToast}
          />
        )}
        {activeTab === 'config' && (
          <ConfigPage
            snapshot={snapshot}
            connected={connected}
            themePref={themePref}
            autoStart={autoStart}
            uwp={uwp}
            serviceStatus={serviceStatus}
            onSnapshot={setSnapshot}
            onThemeChange={(p) => void handleThemeChange(p)}
            onAutoStartChange={(en) => void handleAutoStartChange(en)}
            onUwpChange={setUwp}
            onServiceStatusChange={setServiceStatus}
            onOpenYaml={() => setYamlOpen(true)}
            onToast={showToast}
          />
        )}
      </main>

      <YamlDrawer
        open={yamlOpen}
        onClose={() => setYamlOpen(false)}
        onSaved={setSnapshot}
        onToast={showToast}
      />

      {toast && (
        <div className={`v-toast ${toast.isError ? 'v-toast--error' : ''}`} role="status">
          <span>{toast.msg}</span>
        </div>
      )}
    </div>
  );
};
