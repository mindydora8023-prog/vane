import React, { useEffect, useState } from 'react';
import { backend, onBackendEvent, type DaemonStatePayload } from './bridge';
import { ActiveConnCountLeaf, Segmented, VaneIcons, VaneLogo } from './components/Primitives';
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
  const [windowMaximised, setWindowMaximised] = useState<boolean>(false);
  const [takeoverTransitioning, setTakeoverTransitioning] = useState<boolean>(false);
  const [toast, setToast] = useState<{ msg: string; isError: boolean } | null>(null);

  useEffect(() => {
    let mounted = true;
    let rafId = 0;
    let settleTimer = 0;

    const syncMaximised = () => {
      void backend
        .windowIsMaximised()
        .then((max) => {
          if (mounted) setWindowMaximised(max);
        })
        .catch(() => {});
    };

    const onFocus = () => {
      setWindowFocused(true);
      syncMaximised();
    };
    const onBlur = () => setWindowFocused(false);
    const onResize = () => {
      if (rafId) window.cancelAnimationFrame(rafId);
      rafId = window.requestAnimationFrame(syncMaximised);
      if (settleTimer) window.clearTimeout(settleTimer);
      settleTimer = window.setTimeout(syncMaximised, 80);
    };

    syncMaximised();
    window.addEventListener('focus', onFocus);
    window.addEventListener('blur', onBlur);
    window.addEventListener('resize', onResize);
    return () => {
      mounted = false;
      if (rafId) window.cancelAnimationFrame(rafId);
      if (settleTimer) window.clearTimeout(settleTimer);
      window.removeEventListener('focus', onFocus);
      window.removeEventListener('blur', onBlur);
      window.removeEventListener('resize', onResize);
    };
  }, []);

  const handleToggleMaximise = async () => {
    await backend.windowToggleMaximise();
    try {
      setWindowMaximised(await backend.windowIsMaximised());
    } catch {
      // Ignore query errors during window teardown
    }
    window.setTimeout(() => {
      void backend
        .windowIsMaximised()
        .then(setWindowMaximised)
        .catch(() => {});
    }, 60);
  };

  const showToast = (msg: string, isError = false) => {
    const cleaned = msg.trim().replace(/。+$/, '');
    if (!cleaned) return;
    setToast({ msg: cleaned, isError });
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
    if (!connected || !snapshot || takeoverTransitioning) return;
    setTakeoverTransitioning(true);
    try {
      const updated = await backend.setTakeover(nextEnabled, '');
      setSnapshot(updated);
    } catch (err) {
      showToast(err instanceof Error ? err.message : String(err), true);
    } finally {
      setTakeoverTransitioning(false);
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

  return (
    <div className="v-shell">
      {/* Frameless Windows 11 Mica Drag Strip & Native Fluent Caption Controls */}
      <div
        className="v-winbar"
        onDoubleClick={() => void handleToggleMaximise()}
      >
        <div
          className={`v-win-controls${windowFocused ? '' : ' is-unfocused'}${windowMaximised ? ' is-maximised' : ''}`}
          onDoubleClick={(e) => e.stopPropagation()}
        >
          <button
            type="button"
            className="v-win-btn v-win-btn--min"
            title="最小化"
            aria-label="最小化"
            onClick={() => void backend.windowMinimise()}
          >
            <svg width="10" height="10" viewBox="0 0 10 10" fill="none" aria-hidden="true">
              <path d="M0 5H10" stroke="currentColor" strokeWidth="1" />
            </svg>
          </button>
          <button
            type="button"
            className="v-win-btn v-win-btn--max"
            title={windowMaximised ? '向下还原' : '最大化'}
            aria-label={windowMaximised ? '向下还原' : '最大化'}
            onClick={() => void handleToggleMaximise()}
          >
            {windowMaximised ? (
              <svg width="10" height="10" viewBox="0 0 10 10" fill="none" aria-hidden="true">
                <rect
                  x="0.5"
                  y="2.5"
                  width="7"
                  height="7"
                  rx="0.75"
                  stroke="currentColor"
                  strokeWidth="1"
                />
                <path
                  d="M2.5 2.5V1.25C2.5 0.836 2.836 0.5 3.25 0.5H8.75C9.164 0.5 9.5 0.836 9.5 1.25V6.75C9.5 7.164 9.164 7.5 8.75 7.5H7.5"
                  stroke="currentColor"
                  strokeWidth="1"
                />
              </svg>
            ) : (
              <svg width="10" height="10" viewBox="0 0 10 10" fill="none" aria-hidden="true">
                <rect
                  x="0.5"
                  y="0.5"
                  width="9"
                  height="9"
                  rx="0.75"
                  stroke="currentColor"
                  strokeWidth="1"
                />
              </svg>
            )}
          </button>
          <button
            type="button"
            className="v-win-btn v-win-btn--close"
            title="隐藏至系统托盘"
            aria-label="隐藏至系统托盘"
            onClick={() => void backend.windowClose()}
          >
            <svg width="10" height="10" viewBox="0 0 10 10" fill="none" aria-hidden="true">
              <path
                d="M0.5 0.5L9.5 9.5M9.5 0.5L0.5 9.5"
                stroke="currentColor"
                strokeWidth="1"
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
                  badge: (
                    <ActiveConnCountLeaf
                      initialCount={snapshot?.traffic.activeConns ?? 0}
                      active={activeTab === 'connections'}
                    />
                  ),
                },
                { value: 'config', label: '配置' },
              ]}
            />
          </div>
        </div>
      </header>

      {/* Soft borderless status banner only on daemon disconnect */}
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

      {/* 1:1 Android BannerToastStrip (MainActivity.kt:276-281 & 504-552) */}
      {toast && (
        <div className="v-banner-wrap" style={{ position: 'relative', zIndex: 960 }}>
          <div
            className={`v-banner ${toast.isError ? 'v-banner--toast-error' : 'v-banner--toast'}`}
            role="status"
            onClick={() => setToast(null)}
          >
            <span className="v-banner__text">{toast.msg}</span>
            <VaneIcons.Close
              size={14}
              color={toast.isError ? 'var(--danger)' : 'var(--accent)'}
            />
          </div>
        </div>
      )}

      {/* Active Page Workspace */}
      <main className="v-main">
        {activeTab === 'proxy' && (
          <ProxyPage
            snapshot={snapshot}
            connected={connected}
            takeoverTransitioning={takeoverTransitioning}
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
    </div>
  );
};
