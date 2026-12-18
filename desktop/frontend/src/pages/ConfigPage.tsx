import React, { useEffect, useMemo, useState } from 'react';
import { backend } from '../bridge';
import {
  BottomSheet,
  ChevronRight,
  SectionHeader,
  Segmented,
  VaneButton,
  VaneDialog,
  VaneIcons,
  VaneInsetDivider,
  VaneSecretField,
  VaneSwitch,
  VaneTextField,
} from '../components/Primitives';
import type {
  ConflictError,
  ProviderInput,
  ProviderView,
  SnapshotView,
  ThemePref,
  UWPStatus,
  WindowsServiceStatus,
} from '../types';
import {
  describeExpiry,
  formatBytes,
  formatProviderSubtitle,
  formatRelativeTimeCn,
  formatUsagePercent,
  formatWebDavSyncStatus,
  isPureAscii,
} from '../utils/format';
import './sheets.css';

const STANDARD_UPDATE_OPTIONS: Array<{ value: string; label: string }> = [
  { value: '', label: '手动' },
  { value: '6h', label: '6h' },
  { value: '12h', label: '12h' },
  { value: '24h', label: '24h' },
  { value: '72h', label: '72h' },
];

function cleanBackendDetail(raw?: string): string {
  return (raw ?? '').trim().replace(/[。\s]+$/u, '');
}

export const ConfigPage: React.FC<{
  snapshot?: SnapshotView;
  connected: boolean;
  themePref: ThemePref;
  autoStart: boolean;
  uwp: UWPStatus;
  serviceStatus?: WindowsServiceStatus;
  onSnapshot: (next: SnapshotView) => void;
  onThemeChange: (pref: ThemePref) => void;
  onAutoStartChange: (enabled: boolean) => void;
  onUwpChange: (next: UWPStatus) => void;
  onServiceStatusChange: (next: WindowsServiceStatus) => void;
  onOpenYaml: () => void;
  onToast: (msg: string, isError?: boolean) => void;
}> = ({
  snapshot,
  connected,
  themePref,
  autoStart,
  uwp,
  serviceStatus,
  onSnapshot,
  onThemeChange,
  onAutoStartChange,
  onUwpChange,
  onServiceStatusChange,
  onOpenYaml,
  onToast,
}) => {
  const providers = snapshot?.providers ?? [];

  // Screen 01 & 02: Frictionless Add / Edit Provider Sheet (ConfigScreen.kt:744-906)
  const [providerSheet, setProviderSheet] = useState<{
    open: boolean;
    editing: boolean;
    saving: boolean;
    initialName: string;
    initialInterval: string;
    lastError: string;
    form: ProviderInput;
  }>({
    open: false,
    editing: false,
    saving: false,
    initialName: '',
    initialInterval: '24h',
    lastError: '',
    form: { id: '', name: '', badge: '', url: '', enabled: true, update: '24h' },
  });
  const [refreshingId, setRefreshingId] = useState<string | null>(null);

  // Screen W1: Port & LAN BottomSheet
  const [portSheetOpen, setPortSheetOpen] = useState<boolean>(false);
  const [portText, setPortText] = useState<string>(String(snapshot?.local.mixedPort ?? 17890));
  const [allowLan, setAllowLan] = useState<boolean>(snapshot?.local.allowLan ?? false);
  const [savingPort, setSavingPort] = useState<boolean>(false);

  // Screen W2: Windows Background Service BottomSheet
  const [serviceSheetOpen, setServiceSheetOpen] = useState<boolean>(false);
  const [refreshingSvc, setRefreshingSvc] = useState<boolean>(false);

  // Direct Action States (UWP & DNS Cache)
  const [flushingDns, setFlushingDns] = useState<boolean>(false);
  const [exemptingUwp, setExemptingUwp] = useState<boolean>(false);

  // Screen 12 & C1: WebDAV Encrypted Sync BottomSheet & SyncConflictDialog
  const [syncSheetOpen, setSyncSheetOpen] = useState<boolean>(false);
  const [davUrl, setDavUrl] = useState<string>(
    snapshot?.local.webdav.url || snapshot?.sync.baseUrl || '',
  );
  const [davUser, setDavUser] = useState<string>(
    snapshot?.local.webdav.username || snapshot?.sync.username || '',
  );
  const [davRemotePath, setDavRemotePath] = useState<string>(
    snapshot?.sync.remotePath || 'vane/vane.yaml.enc',
  );
  const [davPassword, setDavPassword] = useState<string>('');
  const [davPassphrase, setDavPassphrase] = useState<string>('');
  const [davDeviceName, setDavDeviceName] = useState<string>(
    snapshot?.sync.deviceName || 'EXAMPLE-PC',
  );
  const [davAutoSync, setDavAutoSync] = useState<boolean>(
    snapshot?.local.webdav.autoSync ?? false,
  );
  const [syncBusy, setSyncBusy] = useState<string | null>(null);
  const [conflict, setConflict] = useState<ConflictError | null>(null);

  const resetSyncFormFromSnapshot = (snap = snapshot) => {
    setDavUrl(snap?.local.webdav.url || snap?.sync.baseUrl || '');
    setDavUser(snap?.local.webdav.username || snap?.sync.username || '');
    setDavRemotePath(snap?.sync.remotePath || 'vane/vane.yaml.enc');
    setDavDeviceName(snap?.sync.deviceName || 'EXAMPLE-PC');
    setDavAutoSync(snap?.local.webdav.autoSync ?? false);
    setDavPassword('');
    setDavPassphrase('');
  };

  const openSyncSheet = () => {
    resetSyncFormFromSnapshot(snapshot);
    setSyncSheetOpen(true);
  };

  const closeSyncSheet = () => {
    setSyncSheetOpen(false);
    resetSyncFormFromSnapshot(snapshot);
  };

  useEffect(() => {
    if (!snapshot) return;
    setPortText(String(snapshot.local.mixedPort));
    setAllowLan(snapshot.local.allowLan);
    if (!syncSheetOpen) {
      setDavUrl(snapshot.local.webdav.url || snapshot.sync.baseUrl || '');
      setDavUser(snapshot.local.webdav.username || snapshot.sync.username || '');
      setDavRemotePath(snapshot.sync.remotePath || 'vane/vane.yaml.enc');
      setDavDeviceName(snapshot.sync.deviceName || 'EXAMPLE-PC');
      setDavAutoSync(snapshot.local.webdav.autoSync);
    }
  }, [
    syncSheetOpen,
    snapshot?.sync.deviceName,
    snapshot?.local.mixedPort,
    snapshot?.local.allowLan,
    snapshot?.local.webdav.autoSync,
    snapshot?.local.webdav.url,
    snapshot?.local.webdav.username,
    snapshot?.sync.baseUrl,
    snapshot?.sync.username,
    snapshot?.sync.remotePath,
  ]);

  // --- Provider Handlers ---

  const openAddProviderSheet = () => {
    setProviderSheet({
      open: true,
      editing: false,
      saving: false,
      initialName: '',
      initialInterval: '24h',
      lastError: '',
      form: { id: '', name: '', badge: '', url: '', enabled: true, update: '24h' },
    });
  };

  const openEditProviderSheet = (p: ProviderView) => {
    const rawUpdate = (p.update ?? '').trim();
    const initialInterval = rawUpdate === '0' ? '' : rawUpdate;
    setProviderSheet({
      open: true,
      editing: true,
      saving: false,
      initialName: p.name || p.id,
      initialInterval,
      lastError: p.lastError || '',
      form: {
        id: p.id,
        name: p.name,
        badge: p.badge,
        url: p.url,
        enabled: p.enabled,
        update: initialInterval,
      },
    });
  };

  const closeProviderSheet = () => {
    setProviderSheet((prev) => ({ ...prev, open: false, saving: false }));
  };

  const intervalOptions = useMemo(() => {
    const init = providerSheet.initialInterval;
    if (STANDARD_UPDATE_OPTIONS.some((o) => o.value.toLowerCase() === init.toLowerCase())) {
      return STANDARD_UPDATE_OPTIONS;
    }
    return [...STANDARD_UPDATE_OPTIONS, { value: init, label: init }];
  }, [providerSheet.initialInterval]);

  const selectedInterval = useMemo(() => {
    const cur = providerSheet.form.update;
    return (
      intervalOptions.find((o) => o.value.toLowerCase() === cur.toLowerCase())?.value ?? cur
    );
  }, [intervalOptions, providerSheet.form.update]);

  const handleToggleProvider = async (p: ProviderView, nextEnabled: boolean) => {
    if (!snapshot || !connected) return;
    const prev = structuredClone(snapshot);
    const optimistic = structuredClone(snapshot);
    const target = optimistic.providers.find((x) => x.id === p.id);
    if (target) target.enabled = nextEnabled;
    onSnapshot(optimistic);

    try {
      const updated = await backend.setProviderEnabled(p.id, nextEnabled);
      onSnapshot(updated);
    } catch (err) {
      onSnapshot(prev);
      onToast(cleanBackendDetail(err instanceof Error ? err.message : String(err)) || '切换订阅状态失败', true);
    }
  };

  const handleRefreshProviders = async (ids: string[]) => {
    if (!connected || refreshingId) return;
    const key = ids.length === 1 ? ids[0] : '__all__';
    setRefreshingId(key);
    onToast('正在刷新订阅节点源…');
    try {
      await backend.refreshProviders(ids);
      const boot = await backend.getBootstrapState();
      if (boot.snapshot) onSnapshot(boot.snapshot);
      onToast('订阅节点池已更新');
    } catch (err) {
      onToast(cleanBackendDetail(err instanceof Error ? err.message : String(err)) || '刷新订阅失败', true);
    } finally {
      setRefreshingId(null);
    }
  };

  const handleSaveProviderSheet = async (e: React.FormEvent) => {
    e.preventDefault();
    const f = providerSheet.form;
    if (!f.url.trim()) return;
    setProviderSheet((prev) => ({ ...prev, saving: true }));
    try {
      const updated = await backend.upsertProvider({
        ...f,
        url: f.url.trim(),
        name: f.name.trim(),
        badge: f.badge.trim(),
      });
      onSnapshot(updated);
      setProviderSheet((prev) => ({ ...prev, open: false, saving: false }));
      onToast('订阅节点池已更新');
    } catch (err) {
      setProviderSheet((prev) => ({ ...prev, saving: false }));
      onToast(cleanBackendDetail(err instanceof Error ? err.message : String(err)) || '保存订阅失败', true);
    }
  };

  const handleDeleteProviderFromSheet = async () => {
    const f = providerSheet.form;
    if (!connected || !f.id) return;
    try {
      const updated = await backend.removeProvider(f.id);
      onSnapshot(updated);
      setProviderSheet((prev) => ({ ...prev, open: false }));
    } catch (err) {
      onToast(cleanBackendDetail(err instanceof Error ? err.message : String(err)) || '删除订阅失败', true);
    }
  };

  // --- Network & System Handlers ---

  const handleSavePortSheet = async () => {
    const parsed = Number.parseInt(portText, 10);
    if (!Number.isInteger(parsed) || parsed < 1 || parsed > 65535) {
      onToast('端口号需在 1 - 65535 之间', true);
      return;
    }
    setSavingPort(true);
    try {
      const updated = await backend.setLocalPortAndLan(parsed, allowLan);
      onSnapshot(updated);
      setPortSheetOpen(false);
      onToast(`监听端口已应用为 ${parsed}${allowLan ? '（允许局域网）' : ''}`);
    } catch (err) {
      onToast(`修改端口失败：${err instanceof Error ? err.message : String(err)}`, true);
    } finally {
      setSavingPort(false);
    }
  };

  const handleCopyTerminalCmd = async (
    shell: 'powershell' | 'cmd' | 'bash',
    label: string,
  ) => {
    try {
      const cmd = await backend.copyTerminalProxyCommand(shell);
      if (cmd && typeof window !== 'undefined' && !(window as unknown as { go?: unknown }).go) {
        await navigator.clipboard?.writeText(cmd);
      }
      onToast(`已复制 ${label} 终端代理命令`);
    } catch (err) {
      onToast(`复制终端命令失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  const handleRefreshServiceStatus = async () => {
    setRefreshingSvc(true);
    try {
      const st = await backend.getWindowsServiceStatus();
      onServiceStatusChange(st);
    } catch (err) {
      onToast(`查询服务状态失败：${err instanceof Error ? err.message : String(err)}`, true);
    } finally {
      setRefreshingSvc(false);
    }
  };

  const handleCopyServiceInstall = async () => {
    try {
      await backend.copyServiceInstallCommand();
      onToast('已复制管理员服务安装命令，请在管理员终端粘贴执行');
    } catch (err) {
      onToast(`复制安装命令失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  const handleExemptUwp = async () => {
    if (!connected || exemptingUwp) return;
    setExemptingUwp(true);
    try {
      const count = await backend.exemptAllUWP();
      const latest = await backend.getUWPStatus();
      onUwpChange(latest);
      onToast(
        count > 0 ? `已新增豁免 ${count} 个 UWP 应用容器` : '所有 UWP 应用均已在豁免列表中',
      );
    } catch (err) {
      onToast(`UWP 回环豁免失败：${err instanceof Error ? err.message : String(err)}`, true);
    } finally {
      setExemptingUwp(false);
    }
  };

  const handleFlushDns = async () => {
    if (!connected || flushingDns) return;
    setFlushingDns(true);
    try {
      const updated = await backend.flushDNSCache();
      onSnapshot(updated);
      onToast('已清空 DNS 与 Fake-IP 缓存并重建核心');
    } catch (err) {
      onToast(cleanBackendDetail(err instanceof Error ? err.message : String(err)) || '清空缓存失败', true);
    } finally {
      setFlushingDns(false);
    }
  };

  // --- Sync & Config Handlers ---

  const handleSaveSyncConfig = async () => {
    if (!davUrl.trim() || !davUser.trim()) return;
    setSyncBusy('save');
    try {
      const updated = await backend.configureSync({
        baseUrl: davUrl.trim(),
        remotePath: (davRemotePath.trim() || 'vane/vane.yaml.enc').trim(),
        username: davUser.trim(),
        deviceName: davDeviceName.trim() || snapshot?.sync.deviceName || 'EXAMPLE-PC',
        password: davPassword,
        passphrase: davPassphrase,
        autoSync: davAutoSync,
      });
      onSnapshot(updated);
      setDavPassword('');
      setDavPassphrase('');
      setSyncSheetOpen(false);
      onToast('WebDAV 凭据已加密保存');
    } catch (err) {
      onToast(cleanBackendDetail(err instanceof Error ? err.message : String(err)) || '保存同步配置失败', true);
    } finally {
      setSyncBusy(null);
    }
  };

  const handleRunSync = async (action: 'sync' | 'push' | 'pull', force = false) => {
    if (syncBusy) return;
    setSyncBusy(action);
    if (force) setConflict(null);
    try {
      const outcome = await backend.runSync(action, force);
      if (outcome.conflict) {
        setConflict(outcome.conflict);
        return;
      }
      setConflict(null);
      const boot = await backend.getBootstrapState();
      if (boot.snapshot) onSnapshot(boot.snapshot);
      const act = outcome.result?.action;
      if (act === 'pushed') {
        onToast('已加密推送 vane.yaml 至 WebDAV');
      } else if (act === 'pulled') {
        onToast(
          outcome.result?.backupWritten
            ? '已备份本地 vane.yaml.bak 并应用远端配置'
            : '已拉取并应用远端 vane.yaml',
        );
      } else {
        onToast('本地与远端配置已一致');
      }
    } catch (err) {
      onToast(cleanBackendDetail(err instanceof Error ? err.message : String(err)) || '同步失败', true);
    } finally {
      setSyncBusy(null);
    }
  };

  const handleToggleMcpWrite = async (next: boolean) => {
    try {
      const updated = await backend.setMCPAllowWrite(next);
      onSnapshot(updated);
      onToast(
        next ? '已允许 MCP 结构化写操作（输出仍强制脱敏）' : '已切换 MCP 为严格只读模式',
      );
    } catch (err) {
      onToast(`更新 MCP 策略失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  // --- Derived Readouts ---

  const activeMixedPort = snapshot?.local.mixedPort ?? 17890;
  const activeAllowLan = snapshot?.local.allowLan ?? false;
  const svcName = serviceStatus?.serviceName || 'VaneServiceV2';
  const serviceStatusLabel = serviceStatus?.running
    ? '运行中'
    : serviceStatus?.installed
      ? '已安装未启动'
      : '未安装';
  const installCmdPreview = serviceStatus?.installCommand || 'vaned.exe install';

  const syncRunning = syncBusy === 'sync' || syncBusy === 'push' || syncBusy === 'pull';
  const syncTrailLabel = formatWebDavSyncStatus(snapshot, syncRunning, Boolean(conflict));
  const lastSyncRel = formatRelativeTimeCn(snapshot?.sync.lastSyncAt) || '尚未同步';
  const lastSyncSubtitle = snapshot?.sync.lastRemoteDevice
    ? `上次同步：${lastSyncRel} · ${snapshot.sync.lastRemoteDevice}`
    : `上次同步：${lastSyncRel}`;
  const mcpAllowWrite = snapshot?.local.mcpAllowWrite ?? false;

  return (
    <div className="v-page-col">
      <div className="v-split v-split--config">
        <div className="v-split__col">
          {/* Group 1: 节点源 (1:1 ConfigScreen.kt:347-527) */}
          <section className="v-group-block" aria-label="节点源" style={{ order: 1 }}>
            <SectionHeader
              title="节点源"
              actionLabel={providers.length > 0 ? '全部刷新' : undefined}
              actionDisabled={!connected || refreshingId !== null || providers.length === 0}
              onAction={() => void handleRefreshProviders([])}
            />

            <div className="v-surface">
              {providers.map((p) => {
                const subtitle = formatProviderSubtitle(p);
                const usedBytes = (p.usage?.upload ?? 0) + (p.usage?.download ?? 0);
                const totalBytes = p.usage?.total ?? 0;
                const pct = formatUsagePercent(usedBytes, totalBytes);
                const expiry = describeExpiry(p.usage?.expire ?? 0);
                const expiryColor =
                  expiry.tone === 'danger'
                    ? 'var(--danger)'
                    : expiry.tone === 'warning'
                      ? 'var(--warning)'
                      : 'var(--text-muted)';
                const showBadge =
                  Boolean(p.badge?.trim()) &&
                  p.badge.trim().toLowerCase() !== (p.name || p.id).trim().toLowerCase();
                const barColor =
                  pct.ratio >= 95
                    ? 'var(--danger)'
                    : pct.ratio >= 85
                      ? 'var(--warning)'
                      : 'var(--accent)';

                return (
                  <React.Fragment key={p.id}>
                    <div
                      role="button"
                      tabIndex={0}
                      aria-label={`编辑订阅源 ${p.name || p.id}`}
                      className="v-provider-row"
                      onClick={() => openEditProviderSheet(p)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter' || e.key === ' ') {
                          e.preventDefault();
                          openEditProviderSheet(p);
                        }
                      }}
                    >
                      <div style={{ flex: 1, minWidth: 0 }}>
                        <div style={{ display: 'flex', alignItems: 'center', gap: '6px', minWidth: 0 }}>
                          <span className="v-row__title v-row__title--medium v-ellipsis">
                            {p.name || p.id}
                          </span>
                          {showBadge && (
                            <span
                              className="tnum"
                              style={{
                                fontSize: '12px',
                                color: 'var(--text-muted)',
                                flexShrink: 0,
                              }}
                            >
                              {p.badge}
                            </span>
                          )}
                        </div>

                        <div
                          className="tnum v-ellipsis"
                          style={{
                            marginTop: '3px',
                            fontSize: '12px',
                            color: 'var(--text-secondary)',
                            lineHeight: 1.35,
                          }}
                        >
                          {subtitle}
                        </div>

                        {totalBytes > 0 ? (
                          <>
                            <div
                              className="v-provider-usage-track"
                              style={{ opacity: p.enabled ? 1 : 0.45 }}
                              aria-hidden="true"
                            >
                              {pct.ratio > 0 && (
                                <div
                                  className="v-provider-usage-fill"
                                  style={{ width: `${pct.ratio}%`, background: barColor }}
                                />
                              )}
                            </div>
                            <div className="v-provider-usage-meta">
                              <span className="v-ellipsis">
                                {`${formatBytes(usedBytes)} / ${formatBytes(totalBytes)}`}
                              </span>
                              {expiry.text && (
                                <span style={{ flexShrink: 0, color: expiryColor }}>
                                  {expiry.text}
                                </span>
                              )}
                            </div>
                          </>
                        ) : expiry.text ? (
                          <div
                            className="tnum"
                            style={{ marginTop: '3px', fontSize: '12px', color: expiryColor }}
                          >
                            {expiry.text}
                          </div>
                        ) : null}
                      </div>

                      <div
                        style={{
                          display: 'inline-flex',
                          alignItems: 'center',
                          gap: '6px',
                          flexShrink: 0,
                        }}
                        onClick={(e) => e.stopPropagation()}
                        onKeyDown={(e) => e.stopPropagation()}
                      >
                        <button
                          type="button"
                          className="v-circle-icon-btn"
                          disabled={!connected || refreshingId !== null}
                          title={`刷新订阅 ${p.name || p.id}`}
                          aria-label={`刷新订阅 ${p.name || p.id}`}
                          onClick={() => void handleRefreshProviders([p.id])}
                        >
                          <VaneIcons.Refresh size={16} />
                        </button>

                        <VaneSwitch
                          checked={p.enabled}
                          disabled={!connected}
                          ariaLabel={`启用订阅源 ${p.name || p.id}`}
                          onChange={(next) => void handleToggleProvider(p, next)}
                        />
                      </div>
                    </div>
                    <VaneInsetDivider startIndent={16} endIndent={16} />
                  </React.Fragment>
                );
              })}

              <button
                type="button"
                className="v-row v-row--add-provider"
                disabled={!connected}
                onClick={openAddProviderSheet}
              >
                <span>+ 添加订阅源</span>
              </button>
            </div>
          </section>

          <footer className="v-version-footer" style={{ order: 4 }}>
            {`Vane ${snapshot?.version || '2.0.0'} · 本地端口 ${activeMixedPort}${
              snapshot?.hostNet?.tailscaleActive ? ' · Tailscale 已协同旁路' : ''
            }`}
          </footer>
        </div>

        <div className="v-split__col">
          {/* Group 2: 网络与系统 */}
          <section className="v-group-block" aria-label="网络与系统" style={{ order: 2 }}>
            <SectionHeader title="网络与系统" />

            <div className="v-surface">
              <button
                type="button"
                className="v-row v-row--nav50"
                onClick={() => {
                  setPortText(String(activeMixedPort));
                  setAllowLan(activeAllowLan);
                  setPortSheetOpen(true);
                }}
              >
                <span className="v-row__body">
                  <span className="v-row__title v-ellipsis">本地混合端口</span>
                </span>
                <span className="v-row__trail tnum">
                  <span className="v-row__trail-val">
                    {`${activeMixedPort} · ${activeAllowLan ? '允许局域网' : '仅本机'}`}
                  </span>
                  <ChevronRight size={15} />
                </span>
              </button>

              <VaneInsetDivider startIndent={16} endIndent={16} />

              <div className="v-row v-row--nav50 v-row--static">
                <div className="v-row__body">
                  <div className="v-row__title v-ellipsis">开机自动启动</div>
                </div>
                <div className="v-row__trail">
                  <VaneSwitch
                    checked={autoStart}
                    ariaLabel="开机自动启动"
                    onChange={onAutoStartChange}
                  />
                </div>
              </div>

              <VaneInsetDivider startIndent={16} endIndent={16} />

              <button
                type="button"
                className="v-row v-row--nav50"
                onClick={() => setServiceSheetOpen(true)}
              >
                <span className="v-row__body">
                  <span className="v-row__title v-ellipsis">Windows 后台服务</span>
                </span>
                <span className="v-row__trail">
                  <span className="v-row__trail-val">{serviceStatusLabel}</span>
                  <ChevronRight size={15} />
                </span>
              </button>

              <VaneInsetDivider startIndent={16} endIndent={16} />

              <button
                type="button"
                className="v-row v-row--nav50"
                disabled={!connected || exemptingUwp}
                onClick={() => void handleExemptUwp()}
              >
                <span className="v-row__body">
                  <span className="v-row__title v-ellipsis">UWP 应用回环豁免</span>
                </span>
                <span className="v-row__trail tnum">
                  <span className="v-row__trail-val">
                    {uwp.exempted > 0 ? `已豁免 ${uwp.exempted} 项` : '一键豁免'}
                  </span>
                  <ChevronRight size={15} />
                </span>
              </button>

              <VaneInsetDivider startIndent={16} endIndent={16} />

              <button
                type="button"
                className="v-row v-row--flush-dns"
                disabled={!connected || flushingDns}
                onClick={() => void handleFlushDns()}
              >
                <span className="v-ellipsis">清空 DNS 与 Fake-IP 缓存</span>
              </button>
            </div>
          </section>

          {/* Group 3: 同步与配置 */}
          <section className="v-group-block" aria-label="同步与配置" style={{ order: 3 }}>
            <SectionHeader title="同步与配置" />

            <div className="v-surface">
              <button type="button" className="v-row v-row--nav50" onClick={openSyncSheet}>
                <span className="v-row__body">
                  <span className="v-row__title v-ellipsis">WebDAV 加密同步</span>
                </span>
                <span className="v-row__trail">
                  <span
                    className="v-row__trail-val"
                    style={!syncRunning && conflict ? { color: 'var(--warning)' } : undefined}
                  >
                    {syncTrailLabel}
                  </span>
                  <ChevronRight size={15} />
                </span>
              </button>

              <VaneInsetDivider startIndent={16} endIndent={16} />

              <button type="button" className="v-row v-row--nav50" onClick={onOpenYaml}>
                <span className="v-row__body">
                  <span className="v-row__title v-ellipsis">vane.yaml 配置文件</span>
                </span>
                <span className="v-row__trail tnum">
                  <span className="v-row__trail-val">{`${snapshot?.routes.length ?? 0} 条规则`}</span>
                  <ChevronRight size={15} />
                </span>
              </button>

              <VaneInsetDivider startIndent={16} endIndent={16} />

              <div className="v-row v-row--nav50 v-row--static">
                <div className="v-row__body">
                  <div className="v-row__title v-ellipsis">MCP 允许写操作</div>
                </div>
                <div className="v-row__trail">
                  <VaneSwitch
                    checked={mcpAllowWrite}
                    disabled={!connected}
                    ariaLabel="MCP 允许写操作"
                    onChange={(next) => void handleToggleMcpWrite(next)}
                  />
                </div>
              </div>

              <VaneInsetDivider startIndent={16} endIndent={16} />

              <div className="v-row v-row--nav50 v-row--static">
                <div className="v-row__body">
                  <div className="v-row__title v-ellipsis">外观主题</div>
                </div>
                <div style={{ width: '150px', flexShrink: 0 }}>
                  <Segmented<ThemePref>
                    height={30}
                    inCard
                    fullWidth
                    ariaLabel="外观主题"
                    value={themePref}
                    onChange={onThemeChange}
                    options={[
                      { value: 'system', label: '自动' },
                      { value: 'light', label: '浅色' },
                      { value: 'dark', label: '深色' },
                    ]}
                  />
                </div>
              </div>
            </div>
          </section>
        </div>
      </div>

      {/* Screen 01 & 02: ProviderDetailSheet (ConfigScreen.kt:744-906) */}
      <BottomSheet
        open={providerSheet.open}
        ariaLabel={providerSheet.editing ? providerSheet.initialName : '添加订阅源'}
        onClose={closeProviderSheet}
        noPadding
      >
        <form
          className="v-cfg-sheet-body"
          onSubmit={(e) => void handleSaveProviderSheet(e)}
        >
          <div className="v-sheet-bar">
            <h3 className="v-sheet-bar__title v-ellipsis" style={{ flex: 1 }}>
              {providerSheet.editing ? providerSheet.initialName : '添加订阅源'}
            </h3>
            {providerSheet.editing && (
              <button
                type="button"
                className="v-sheet-bar__action v-sheet-bar__action--danger"
                disabled={!connected || providerSheet.saving}
                onClick={() => void handleDeleteProviderFromSheet()}
              >
                删除订阅
              </button>
            )}
          </div>

          {providerSheet.editing &&
            providerSheet.form.enabled &&
            Boolean(providerSheet.lastError.trim()) && (
              <div className="v-cfg-warn-box" role="status">
                {`上次拉取提示：${cleanBackendDetail(providerSheet.lastError)}`}
              </div>
            )}

          <VaneTextField
            label="订阅地址"
            placeholder="https://..."
            asciiMono
            value={providerSheet.form.url}
            onValueChange={(val) =>
              setProviderSheet((p) => ({ ...p, form: { ...p.form, url: val } }))
            }
          />

          <div className="v-cfg-grid-62-38">
            <VaneTextField
              label="名称（选填）"
              placeholder="例如 主力专线"
              value={providerSheet.form.name}
              onValueChange={(val) =>
                setProviderSheet((p) => ({ ...p, form: { ...p.form, name: val } }))
              }
            />
            <VaneTextField
              label="短标（选填）"
              placeholder="主力"
              value={providerSheet.form.badge}
              onValueChange={(val) =>
                setProviderSheet((p) => ({ ...p, form: { ...p.form, badge: val } }))
              }
            />
          </div>

          <div>
            <div className="v-cfg-seg-label">自动更新周期</div>
            <Segmented<string>
              height={34}
              fullWidth
              ariaLabel="自动更新周期"
              options={intervalOptions}
              value={selectedInterval}
              onChange={(val) =>
                setProviderSheet((p) => ({ ...p, form: { ...p.form, update: val } }))
              }
            />
          </div>

          <div className="v-cfg-spacer-4" aria-hidden="true" />

          <div className="v-cfg-grid-2">
            <VaneButton variant="secondary" onClick={closeProviderSheet}>
              取消
            </VaneButton>
            <VaneButton
              type="submit"
              variant="primary"
              disabled={!connected || providerSheet.saving || !providerSheet.form.url.trim()}
            >
              保存并更新
            </VaneButton>
          </div>
        </form>
      </BottomSheet>

      {/* Screen W1: 本地混合端口 BottomSheet (PARITY.md W1) */}
      <BottomSheet
        open={portSheetOpen}
        ariaLabel="本地混合端口"
        onClose={() => setPortSheetOpen(false)}
        noPadding
      >
        <div className="v-cfg-sheet-body">
          <div className="v-sheet-bar">
            <h3 className="v-sheet-bar__title v-ellipsis">本地混合端口</h3>
          </div>

          <VaneTextField
            label="混合监听端口（1 - 65535）"
            placeholder="17890"
            inputMode="numeric"
            asciiMono
            value={portText}
            onValueChange={setPortText}
          />

          <div className="v-cfg-sheet-card">
            <div className="v-sheet-switch-card-row">
              <div style={{ flex: 1, minWidth: 0 }}>
                <div style={{ fontSize: '15px', color: 'var(--text-primary)' }}>
                  允许局域网接入
                </div>
                <div
                  style={{
                    marginTop: '2px',
                    fontSize: '12px',
                    color: 'var(--text-muted)',
                    lineHeight: 1.35,
                  }}
                >
                  开启后允许同一局域网内的其他设备连接此代理端口
                </div>
              </div>
              <VaneSwitch
                checked={allowLan}
                disabled={!connected}
                ariaLabel="允许局域网接入"
                onChange={setAllowLan}
              />
            </div>
          </div>

          <div>
            <div className="v-cfg-seg-label">复制终端代理命令</div>
            <div className="v-cfg-grid-3-gap8">
              <VaneButton
                variant="secondary"
                onClick={() => void handleCopyTerminalCmd('powershell', 'PowerShell')}
              >
                PowerShell
              </VaneButton>
              <VaneButton
                variant="secondary"
                onClick={() => void handleCopyTerminalCmd('cmd', 'CMD')}
              >
                CMD
              </VaneButton>
              <VaneButton
                variant="secondary"
                onClick={() => void handleCopyTerminalCmd('bash', 'Bash')}
              >
                Bash
              </VaneButton>
            </div>
          </div>

          <div className="v-cfg-spacer-4" aria-hidden="true" />

          <div className="v-cfg-grid-2">
            <VaneButton variant="secondary" onClick={() => setPortSheetOpen(false)}>
              取消
            </VaneButton>
            <VaneButton
              variant="primary"
              disabled={!connected || savingPort || !portText.trim()}
              onClick={() => void handleSavePortSheet()}
            >
              保存端口设置
            </VaneButton>
          </div>
        </div>
      </BottomSheet>

      {/* Screen W2: Windows 后台服务 BottomSheet (PARITY.md W2) */}
      <BottomSheet
        open={serviceSheetOpen}
        ariaLabel="Windows 后台服务"
        onClose={() => setServiceSheetOpen(false)}
        noPadding
      >
        <div className="v-cfg-sheet-body">
          <div className="v-sheet-bar">
            <h3 className="v-sheet-bar__title v-ellipsis" style={{ flex: 1 }}>
              Windows 后台服务
            </h3>
            <button
              type="button"
              className="v-sheet-bar__action"
              disabled={refreshingSvc}
              onClick={() => void handleRefreshServiceStatus()}
            >
              {refreshingSvc ? '刷新中…' : '刷新状态'}
            </button>
          </div>

          <div className="v-cfg-sheet-card">
            <div className="v-conn-kv-row">
              <span className="v-conn-kv-label">服务标识</span>
              <span
                className={`v-conn-kv-val v-ellipsis ${isPureAscii(svcName) ? 'mono' : ''}`}
                style={{ fontWeight: 500 }}
              >
                {svcName}
              </span>
            </div>

            <VaneInsetDivider startIndent={16} endIndent={16} />

            <div className="v-conn-kv-row">
              <span className="v-conn-kv-label">运行状态</span>
              <span className="v-conn-kv-val v-ellipsis" style={{ fontWeight: 500 }}>
                {serviceStatusLabel}
              </span>
            </div>

            {serviceStatus?.legacyV1Running && (
              <>
                <VaneInsetDivider startIndent={16} endIndent={16} />
                <div className="v-sheet-switch-card-row">
                  <div style={{ flex: 1, minWidth: 0 }}>
                    <div style={{ fontSize: '14px', fontWeight: 500, color: 'var(--warning)' }}>
                      检测到旧版 VaneService 仍在运行
                    </div>
                    <div
                      style={{
                        marginTop: '2px',
                        fontSize: '12px',
                        color: 'var(--text-muted)',
                        lineHeight: 1.35,
                      }}
                    >
                      执行下方管理员安装命令时将自动平滑停用并接管旧版服务
                    </div>
                  </div>
                </div>
              </>
            )}
          </div>

          <VaneTextField
            label="管理员终端安装命令"
            asciiMono
            value={installCmdPreview}
            onValueChange={() => {}}
          />

          <div className="v-cfg-spacer-4" aria-hidden="true" />

          <div className="v-cfg-grid-2">
            <VaneButton variant="secondary" onClick={() => setServiceSheetOpen(false)}>
              关闭
            </VaneButton>
            <VaneButton variant="primary" onClick={() => void handleCopyServiceInstall()}>
              复制安装命令
            </VaneButton>
          </div>
        </div>
      </BottomSheet>

      {/* Screen 12: WebDavSyncSheet (ConfigScreen.kt:1054-1233) */}
      <BottomSheet
        open={syncSheetOpen}
        ariaLabel="WebDAV 加密同步"
        onClose={closeSyncSheet}
        noPadding
      >
        <div className="v-cfg-sheet-body">
          <div className="v-sheet-bar">
            <h3 className="v-sheet-bar__title v-ellipsis">WebDAV 加密同步</h3>
          </div>

          {Boolean(snapshot?.sync.configured) && (
            <div className="v-cfg-grid-3-gap8">
              <VaneButton
                variant="primary"
                disabled={!connected || syncRunning}
                onClick={() => void handleRunSync('sync', false)}
              >
                {syncRunning ? '同步中…' : '智能同步'}
              </VaneButton>
              <VaneButton
                variant="secondary"
                disabled={!connected || syncRunning}
                onClick={() => void handleRunSync('push', false)}
              >
                推送
              </VaneButton>
              <VaneButton
                variant="secondary"
                disabled={!connected || syncRunning}
                onClick={() => void handleRunSync('pull', false)}
              >
                拉取
              </VaneButton>
            </div>
          )}

          <VaneTextField
            label="服务器地址"
            placeholder="https://dav.example.com/dav"
            asciiMono
            value={davUrl}
            onValueChange={setDavUrl}
          />

          <div className="v-cfg-grid-2">
            <VaneTextField
              label="用户名"
              placeholder="user"
              asciiMono
              value={davUser}
              onValueChange={setDavUser}
            />
            <VaneTextField
              label="远端路径"
              placeholder="vane/vane.yaml.enc"
              asciiMono
              value={davRemotePath}
              onValueChange={setDavRemotePath}
            />
          </div>

          <div className="v-cfg-grid-2">
            <VaneSecretField
              label="WebDAV 密码"
              placeholder={snapshot?.sync.hasSecrets ? '已保存' : '应用专用密码'}
              value={davPassword}
              onValueChange={setDavPassword}
            />
            <VaneSecretField
              label="端到端加密口令"
              placeholder={snapshot?.sync.hasSecrets ? '已保存' : '双端一致口令'}
              value={davPassphrase}
              onValueChange={setDavPassphrase}
            />
          </div>

          <VaneTextField
            label="设备标识"
            placeholder="EXAMPLE-PC"
            asciiMono
            value={davDeviceName}
            onValueChange={setDavDeviceName}
          />

          <div className="v-cfg-sheet-card">
            <div className="v-sheet-switch-card-row">
              <div style={{ flex: 1, minWidth: 0 }}>
                <div style={{ fontSize: '15px', color: 'var(--text-primary)' }}>
                  配置变更后自动同步
                </div>
                <div
                  className="tnum v-ellipsis"
                  style={{
                    marginTop: '2px',
                    fontSize: '12px',
                    color: 'var(--text-muted)',
                  }}
                >
                  {lastSyncSubtitle}
                </div>
              </div>
              <VaneSwitch
                checked={davAutoSync}
                ariaLabel="配置变更后自动同步"
                onChange={setDavAutoSync}
              />
            </div>
          </div>

          <div className="v-cfg-grid-2">
            <VaneButton variant="secondary" onClick={closeSyncSheet}>
              关闭
            </VaneButton>
            <VaneButton
              variant="primary"
              disabled={!connected || syncBusy !== null || !davUrl.trim() || !davUser.trim()}
              onClick={() => void handleSaveSyncConfig()}
            >
              保存凭据
            </VaneButton>
          </div>
        </div>
      </BottomSheet>

      {/* Modal C1: SyncConflictDialog (ConfigScreen.kt:1236-1272) */}
      <VaneDialog
        open={Boolean(conflict)}
        title="同步冲突保护"
        onClose={() => setConflict(null)}
        actions={
          <>
            <VaneButton variant="secondary" onClick={() => setConflict(null)}>
              取消
            </VaneButton>
            <VaneButton
              variant="secondary"
              disabled={syncRunning}
              onClick={() => void handleRunSync('push', true)}
            >
              推送本机
            </VaneButton>
            <VaneButton
              variant="primary"
              disabled={syncRunning}
              onClick={() => void handleRunSync('pull', true)}
            >
              备份并拉取
            </VaneButton>
          </>
        }
      >
        <div>
          {`本机配置与远端设备（${conflict?.remoteDevice || '未知设备'}）均存在未合并改动。`}
        </div>
        <div style={{ fontSize: '13px', color: 'var(--accent)' }}>
          选择拉取远端时，系统会自动将本机配置备份为 vane.yaml.bak，确保手写规则零丢失。
        </div>
      </VaneDialog>
    </div>
  );
};
