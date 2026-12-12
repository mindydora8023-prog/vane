import React, { useEffect, useState } from 'react';
import { backend, onBackendEvent, type DaemonStatePayload } from './bridge';
import { Segmented, SpeedReadout, VaneLogo, VaneSwitch } from './components/Primitives';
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
} from './types';

function resolveInitialTab(): TabKey {
  const q = new URLSearchParams(window.location.search).get('tab');
  if (q === 'connections' || q === 'config') return q;
  return 'proxy';
}

export const App: React.FC = () => {
  const [activeTab, setActiveTab] = useState<TabKey>(resolveInitialTab);
  const [connected, setConnected] = useState<boolean>(false);
  const [pipeName, setPipeName] = useState<string>('\\\\.\\pipe\\vane');
  const [daemonError, setDaemonError] = useState<string>('');
  const [reconnecting, setReconnecting] = useState<boolean>(false);

  const [themePref, setThemePref] = useState<ThemePref>('system');
  const [effectiveTheme, setEffectiveTheme] = useState<EffectiveTheme>(() =>
    new URLSearchParams(window.location.search).get('theme') === 'dark' ? 'dark' : 'light',
  );
  const [autoStart, setAutoStart] = useState<boolean>(false);
  const [uwp, setUwp] = useState<UWPStatus>({ supported: true, total: 0, exempted: 0 });
  const [snapshot, setSnapshot] = useState<SnapshotView | undefined>(undefined);

  const [yamlOpen, setYamlOpen] = useState<boolean>(() =>
    new URLSearchParams(window.location.search).get('drawer') === 'yaml',
  );
  const [toast, setToast] = useState<{ msg: string; isError: boolean } | null>(null);

  const showToast = (msg: string, isError = false) => {
    setToast({ msg, isError });
  };

  useEffect(() => {
    if (!toast) return;
    const t = window.setTimeout(() => setToast(null), 3200);
    return () => window.clearTimeout(t);
  }, [toast]);

  // Synchronize <html data-theme="..."> immediately on effectiveTheme change
  useEffect(() => {
    document.documentElement.setAttribute('data-theme', effectiveTheme);
  }, [effectiveTheme]);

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
      setEffectiveTheme(
        urlTheme === 'dark' ? 'dark' : urlTheme === 'light' ? 'light' : boot.effectiveTheme,
      );
      setAutoStart(boot.autoStart);
      setUwp(boot.uwp);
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
        setThemePref(th.themePref);
        setEffectiveTheme(th.effectiveTheme === 'dark' ? 'dark' : 'light');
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
  const takeoverMethod: TakeoverMethod = snapshot?.local.takeoverMethod ?? 'system-proxy';
  const routingMode: RoutingMode = snapshot?.local.mode ?? 'rule';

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
      {/* Compact Single-Row TopBar (all controls strictly 28px + 36x20 Master Switch) */}
      <header className="v-topbar">
        <div className="v-brand">
          <VaneLogo active={connected && takeoverEnabled} />
          <span className="v-brand__name">Vane</span>
        </div>

        <Segmented<TabKey>
          size="sm"
          ariaLabel="主视图导航"
          value={activeTab}
          onChange={setActiveTab}
          options={[
            { value: 'proxy', label: '代理' },
            { value: 'connections', label: '连接' },
            { value: 'config', label: '配置' },
          ]}
        />

        <div className="v-topbar__right">
          <SpeedReadout
            initialUp={snapshot?.traffic.upBps ?? 0}
            initialDown={snapshot?.traffic.downBps ?? 0}
          />

          <Segmented<RoutingMode>
            size="sm"
            ariaLabel="路由分流模式"
            value={routingMode}
            disabled={!connected}
            onChange={(m) => void handleChangeMode(m)}
            options={[
              { value: 'rule', label: '规则' },
              { value: 'global', label: '全局' },
              { value: 'direct', label: '直连' },
            ]}
          />

          <div className="v-takeover-box">
            <Segmented<TakeoverMethod>
              size="sm"
              ariaLabel="流量接管方式"
              value={takeoverMethod}
              disabled={!connected}
              onChange={(m) => void handleChangeMethod(m)}
              options={[
                { value: 'system-proxy', label: '系统代理' },
                { value: 'tun', label: 'TUN' },
              ]}
            />
            <VaneSwitch
              checked={connected && takeoverEnabled}
              disabled={!connected}
              ariaLabel="代理总开关"
              onChange={(next) => void handleToggleTakeover(next)}
            />
          </div>
        </div>
      </header>

      {/* Non-blocking Daemon Offline Status Bar or Degradation Warning Bar (zero full-screen splash!) */}
      {!connected && (
        <div className="v-banner-wrap">
          <div className="v-banner" role="status">
            <div className="v-banner__main">
              <strong>本地核心服务未连接</strong>
              <span className="v-ellipsis">
                管道 <span className="mono">{pipeName}</span> 暂不可达
                {daemonError ? ` · ${daemonError}` : ''}
              </span>
            </div>
            <button
              type="button"
              className="v-btn v-ctl--sm"
              disabled={reconnecting}
              onClick={() => void handleReconnect()}
            >
              <span className="v-text-cap">{reconnecting ? '连接中…' : '立即重连'}</span>
            </button>
          </div>
        </div>
      )}

      {connected && warnings.length > 0 && (
        <div className="v-banner-wrap">
          <div className="v-banner" role="status">
            <div className="v-banner__main">
              <strong>容错降级提示</strong>
              <span className="v-ellipsis" title={warnings.join('；')}>
                {warnings[0]}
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
            onSnapshot={setSnapshot}
            onThemeChange={(p) => void handleThemeChange(p)}
            onAutoStartChange={(en) => void handleAutoStartChange(en)}
            onUwpChange={setUwp}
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
