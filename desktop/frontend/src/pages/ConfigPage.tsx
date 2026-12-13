import React, { useEffect, useState } from 'react';
import { backend } from '../bridge';
import {
  ChevronRight,
  SectionHeader,
  Segmented,
  Select,
  SlideSheet,
  VaneSwitch,
  type SelectOption,
} from '../components/Primitives';
import type {
  ConflictError,
  MigrateV1Result,
  ProviderInput,
  ProviderView,
  SnapshotView,
  ThemePref,
  UWPStatus,
  WindowsServiceStatus,
} from '../types';
import {
  formatBytes,
  formatExpiryDays,
  formatRelativeTimeCn,
  formatTimestamp,
  formatUsagePercent,
  isPureAscii,
  redactUrlToOrigin,
} from '../utils/format';

const UPDATE_OPTIONS: SelectOption[] = [
  { value: '', label: '手动更新' },
  { value: '6h', label: '每 6 小时' },
  { value: '12h', label: '每 12 小时' },
  { value: '24h', label: '每 24 小时' },
  { value: '72h', label: '每 72 小时' },
];

function formatCompactHost(rawUrl?: string, redactedUrl?: string): string {
  const origin = redactUrlToOrigin(rawUrl, redactedUrl);
  if (!origin || origin === '<redacted>') return '';
  return origin.replace(/^https?:\/\//i, '').replace(/\/+$/, '');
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
  const totalInlineNodes = snapshot?.config?.nodes?.length ?? 0;
  const inlineCount = (snapshot?.config?.nodes ?? []).filter((n) => n.enabled !== false).length;

  // SlideSheet 1: Frictionless Add / Edit Provider
  const [providerSheet, setProviderSheet] = useState<{
    open: boolean;
    editing: boolean;
    saving: boolean;
    redactedOrigin: string;
    form: ProviderInput;
  }>({
    open: false,
    editing: false,
    saving: false,
    redactedOrigin: '',
    form: { id: '', name: '', badge: '', url: '', enabled: true, update: '24h' },
  });
  const [refreshingId, setRefreshingId] = useState<string | null>(null);

  // SlideSheet 2: Port & LAN
  const [portSheetOpen, setPortSheetOpen] = useState<boolean>(false);
  const [portText, setPortText] = useState<string>(String(snapshot?.local.mixedPort ?? 17890));
  const [allowLan, setAllowLan] = useState<boolean>(snapshot?.local.allowLan ?? false);
  const [savingPort, setSavingPort] = useState<boolean>(false);

  // SlideSheet 3: Windows Background Service
  const [serviceSheetOpen, setServiceSheetOpen] = useState<boolean>(false);
  const [refreshingSvc, setRefreshingSvc] = useState<boolean>(false);

  // Direct Action States (UWP & DNS Cache)
  const [flushingDns, setFlushingDns] = useState<boolean>(false);
  const [exemptingUwp, setExemptingUwp] = useState<boolean>(false);

  // SlideSheet 4: WebDAV End-to-End Encrypted Sync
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
  const [davAutoSync, setDavAutoSync] = useState<boolean>(
    snapshot?.local.webdav.autoSync ?? false,
  );
  const [syncBusy, setSyncBusy] = useState<string | null>(null);
  const [conflict, setConflict] = useState<ConflictError | null>(null);

  // SlideSheet 5: Migrate from Vane v1
  const [migrateOpen, setMigrateOpen] = useState<boolean>(false);
  const [migrateFromDir, setMigrateFromDir] = useState<string>('');
  const [migratePreview, setMigratePreview] = useState<MigrateV1Result | null>(null);
  const [migrateBusy, setMigrateBusy] = useState<boolean>(false);

  useEffect(() => {
    if (!snapshot) return;
    setPortText(String(snapshot.local.mixedPort));
    setAllowLan(snapshot.local.allowLan);
    if (!davUrl && (snapshot.local.webdav.url || snapshot.sync.baseUrl)) {
      setDavUrl(snapshot.local.webdav.url || snapshot.sync.baseUrl || '');
    }
    if (!davUser && (snapshot.local.webdav.username || snapshot.sync.username)) {
      setDavUser(snapshot.local.webdav.username || snapshot.sync.username || '');
    }
    if (snapshot.sync.remotePath && davRemotePath === 'vane/vane.yaml.enc') {
      setDavRemotePath(snapshot.sync.remotePath);
    }
    setDavAutoSync(snapshot.local.webdav.autoSync);
  }, [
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
      redactedOrigin: '',
      form: { id: '', name: '', badge: '', url: '', enabled: true, update: '24h' },
    });
  };

  const openEditProviderSheet = (p: ProviderView) => {
    setProviderSheet({
      open: true,
      editing: true,
      saving: false,
      redactedOrigin: formatCompactHost(p.url, p.redactedUrl),
      form: {
        id: p.id,
        name: p.name,
        badge: p.badge,
        url: p.url,
        enabled: p.enabled,
        update: p.update || '',
      },
    });
  };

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
      onToast(`切换订阅状态失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  const handleRefreshProviders = async (ids: string[]) => {
    if (!connected || refreshingId) return;
    const key = ids.length === 1 ? ids[0] : '__all__';
    setRefreshingId(key);
    try {
      await backend.refreshProviders(ids);
      const boot = await backend.getBootstrapState();
      if (boot.snapshot) onSnapshot(boot.snapshot);
      onToast(ids.length === 1 ? '订阅节点已刷新' : '全部启用订阅已刷新');
    } catch (err) {
      onToast(`刷新订阅失败：${err instanceof Error ? err.message : String(err)}`, true);
    } finally {
      setRefreshingId(null);
    }
  };

  const handleSaveProviderSheet = async (e: React.FormEvent) => {
    e.preventDefault();
    const f = providerSheet.form;
    if (!f.url.trim()) {
      onToast('请粘贴订阅链接 URL', true);
      return;
    }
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
      onToast(
        providerSheet.editing ? '已保存并更新订阅源' : '已添加订阅源并自动拉取节点池',
      );
    } catch (err) {
      setProviderSheet((prev) => ({ ...prev, saving: false }));
      onToast(`保存订阅失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  const handleCopyProviderUrlFromSheet = async () => {
    const f = providerSheet.form;
    if (!f.id) return;
    try {
      await backend.copyProviderURL(f.id, f.url);
      onToast(`已复制「${f.name || f.id}」订阅链接`);
    } catch (err) {
      onToast(`复制失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  const handleDeleteProviderFromSheet = async () => {
    const f = providerSheet.form;
    if (!connected || !f.id) return;
    try {
      const updated = await backend.removeProvider(f.id);
      onSnapshot(updated);
      setProviderSheet((prev) => ({ ...prev, open: false }));
      onToast(`已移除订阅源「${f.name || f.id}」`);
    } catch (err) {
      onToast(`删除订阅失败：${err instanceof Error ? err.message : String(err)}`, true);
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
      onToast('已清空 DNS / Fake-IP 缓存并热重建实例');
    } catch (err) {
      onToast(`清空缓存失败：${err instanceof Error ? err.message : String(err)}`, true);
    } finally {
      setFlushingDns(false);
    }
  };

  // --- Sync & Config Handlers ---

  const handleToggleAutoSync = async (nextAuto: boolean) => {
    setDavAutoSync(nextAuto);
    const effectiveUrl = (
      davUrl.trim() ||
      snapshot?.local.webdav.url ||
      snapshot?.sync.baseUrl ||
      ''
    ).trim();
    if (!connected || !effectiveUrl) {
      return;
    }
    try {
      const updated = await backend.configureSync({
        baseUrl: effectiveUrl,
        remotePath: (davRemotePath.trim() || 'vane/vane.yaml.enc').trim(),
        username: (
          davUser.trim() ||
          snapshot?.local.webdav.username ||
          snapshot?.sync.username ||
          ''
        ).trim(),
        deviceName: snapshot?.sync.deviceName || 'Windows-11-Desktop',
        password: '',
        passphrase: '',
        autoSync: nextAuto,
      });
      onSnapshot(updated);
      onToast(nextAuto ? '已开启 WebDAV 自动加密同步' : '已关闭 WebDAV 自动同步');
    } catch (err) {
      setDavAutoSync(!nextAuto);
      onToast(`更新自动同步失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  const handleSaveSyncConfig = async () => {
    if (!davUrl.trim()) {
      onToast('请输入 WebDAV 服务器地址', true);
      return;
    }
    setSyncBusy('save');
    try {
      const updated = await backend.configureSync({
        baseUrl: davUrl.trim(),
        remotePath: (davRemotePath.trim() || 'vane/vane.yaml.enc').trim(),
        username: davUser.trim(),
        deviceName: snapshot?.sync.deviceName || 'Windows-11-Desktop',
        password: davPassword,
        passphrase: davPassphrase,
        autoSync: davAutoSync,
      });
      onSnapshot(updated);
      setDavPassword('');
      setDavPassphrase('');
      onToast('已保存 WebDAV 同步配置与加密凭据');
    } catch (err) {
      onToast(`保存同步配置失败：${err instanceof Error ? err.message : String(err)}`, true);
    } finally {
      setSyncBusy(null);
    }
  };

  const handleTestSync = async () => {
    setSyncBusy('test');
    try {
      await backend.testSyncConnection();
      onToast('WebDAV 连接与鉴权测试通过');
    } catch (err) {
      onToast(`连接测试失败：${err instanceof Error ? err.message : String(err)}`, true);
    } finally {
      setSyncBusy(null);
    }
  };

  const handleRunSync = async (action: 'sync' | 'push' | 'pull', force = false) => {
    setSyncBusy(action);
    try {
      const outcome = await backend.runSync(action, force);
      if (outcome.conflict) {
        setConflict(outcome.conflict);
        setSyncSheetOpen(true);
        onToast('检测到双端并发修改冲突，请选择保留方向', true);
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
            ? '已自动备份 vane.yaml.bak 并拉取远端配置'
            : '已从 WebDAV 解密拉取最新配置',
        );
      } else {
        onToast('双端配置已处于最新一致状态');
      }
    } catch (err) {
      onToast(`同步失败：${err instanceof Error ? err.message : String(err)}`, true);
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

  const handlePreviewMigrateV1 = async () => {
    setMigrateBusy(true);
    try {
      const res = await backend.migrateV1(migrateFromDir.trim(), false);
      setMigratePreview(res);
    } catch (err) {
      onToast(`读取 v1 配置失败：${err instanceof Error ? err.message : String(err)}`, true);
    } finally {
      setMigrateBusy(false);
    }
  };

  const handleApplyMigrateV1 = async () => {
    setMigrateBusy(true);
    try {
      const res = await backend.migrateV1(migrateFromDir.trim(), true);
      const boot = await backend.getBootstrapState();
      if (boot.snapshot) onSnapshot(boot.snapshot);
      setMigrateOpen(false);
      setMigratePreview(null);
      onToast(
        `已完成 v1 导入（订阅 ${res.report.providersMigrated} · 自建 ${res.report.inlineNodesAdded} · 规则 ${res.report.routesMigrated}）`,
      );
    } catch (err) {
      onToast(`应用 v1 迁移失败：${err instanceof Error ? err.message : String(err)}`, true);
    } finally {
      setMigrateBusy(false);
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
  const installCmdPreview =
    serviceStatus?.installCommand || 'vaned.exe service install';
  const syncConfigured = Boolean(snapshot?.sync.configured);
  const syncTrailLabel = conflict
    ? '待处理冲突'
    : syncConfigured
      ? (snapshot?.local.webdav.autoSync ?? davAutoSync)
        ? '自动同步'
        : '已配置'
      : '未配置';
  const mcpAllowWrite = snapshot?.local.mcpAllowWrite ?? false;

  return (
    <div className="v-page-col">
      {/* Group 1: 节点源 (1:1 ConfigScreen.kt:344-448 + praised 3px quota bar & remaining days) */}
      <section className="v-group-block" aria-label="节点源">
        <SectionHeader
          title="节点源"
          actionLabel={
            providers.length > 0
              ? refreshingId === '__all__'
                ? '刷新中…'
                : '全部刷新'
              : undefined
          }
          actionDisabled={!connected || refreshingId !== null || providers.length === 0}
          onAction={() => void handleRefreshProviders([])}
        />

        <div className="v-surface">
          {providers.length === 0 && totalInlineNodes === 0 ? (
            <>
              <div className="v-empty">尚未添加远程订阅源</div>
              <div className="v-hairline v-hairline--inset16" aria-hidden="true" />
            </>
          ) : (
            providers.map((p, idx) => {
              const hostOnly = formatCompactHost(p.url, p.redactedUrl);
              const usedBytes = (p.usage?.upload ?? 0) + (p.usage?.download ?? 0);
              const totalBytes = p.usage?.total ?? 0;
              const pct = formatUsagePercent(usedBytes, totalBytes);
              const expiry = formatExpiryDays(p.usage?.expire ?? 0);
              const relUpdated = formatRelativeTimeCn(p.updatedAt);
              const showBadge =
                Boolean(p.badge) &&
                p.badge.trim().toLowerCase() !== (p.name || p.id).trim().toLowerCase();
              const barColor =
                pct.ratio >= 95
                  ? 'var(--danger)'
                  : pct.ratio >= 85
                    ? 'var(--warning)'
                    : 'var(--accent-chart)';

              return (
                <React.Fragment key={p.id}>
                  {idx > 0 && <div className="v-hairline v-hairline--inset16" aria-hidden="true" />}
                  <div
                    role="button"
                    tabIndex={0}
                    aria-label={`编辑订阅源 ${p.name || p.id}`}
                    className="v-row v-row--tall"
                    style={{ cursor: 'pointer', alignItems: 'center' }}
                    onClick={() => openEditProviderSheet(p)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter' || e.key === ' ') {
                        e.preventDefault();
                        openEditProviderSheet(p);
                      }
                    }}
                  >
                    <div className="v-row__body">
                      <div style={{ display: 'flex', alignItems: 'center', gap: '6px', minWidth: 0 }}>
                        <span className="v-row__title v-row__title--medium v-ellipsis">
                          {p.name || p.id}
                        </span>
                        {showBadge && (
                          <span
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
                        className="v-row__sub tnum v-ellipsis"
                        style={{ color: 'var(--text-secondary)' }}
                      >
                        {hostOnly && isPureAscii(hostOnly) ? (
                          <span className="mono">{hostOnly}</span>
                        ) : (
                          <span>{hostOnly || '订阅源'}</span>
                        )}
                        <span>{` · ${p.nodeCount} 节点`}</span>
                        {!p.enabled ? (
                          <span>{' · 已停用'}</span>
                        ) : p.lastError ? (
                          <span style={{ color: 'var(--warning)' }} title={p.lastError}>
                            {' · 刷新异常，沿用缓存'}
                          </span>
                        ) : relUpdated ? (
                          <span>{` · ${relUpdated}`}</span>
                        ) : null}
                      </div>

                      {totalBytes > 0 && (
                        <>
                          <div className="v-usage-bar" style={{ marginTop: '5px' }} aria-hidden="true">
                            <div
                              className="v-usage-bar__fill"
                              style={{ width: `${pct.ratio}%`, background: barColor }}
                            />
                          </div>
                          <div
                            className="v-row__sub tnum"
                            style={{
                              display: 'flex',
                              alignItems: 'center',
                              justifyContent: 'space-between',
                              gap: '8px',
                              marginTop: '2px',
                            }}
                          >
                            <span className="v-ellipsis">
                              {`${formatBytes(usedBytes)} / ${formatBytes(totalBytes)}`}
                            </span>
                            {expiry && <span style={{ flexShrink: 0 }}>{expiry}</span>}
                          </div>
                        </>
                      )}
                    </div>

                    <div
                      className="v-row__trail"
                      style={{
                        alignSelf: 'center',
                        display: 'inline-flex',
                        alignItems: 'center',
                        gap: '6px',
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
                        <svg width="16" height="16" viewBox="0 0 16 16" fill="none" className="v-svg">
                          <path
                            d="M13.2 8A5.2 5.2 0 1 1 11.7 4.35L13.4 4.4M13.4 2.3V4.5H11.2"
                            stroke="currentColor"
                            strokeWidth="1.5"
                            strokeLinecap="round"
                            strokeLinejoin="round"
                          />
                        </svg>
                      </button>

                      <VaneSwitch
                        checked={p.enabled}
                        disabled={!connected}
                        ariaLabel={`启用订阅源 ${p.name || p.id}`}
                        onChange={(next) => void handleToggleProvider(p, next)}
                      />
                    </div>
                  </div>
                </React.Fragment>
              );
            })
          )}

          {totalInlineNodes > 0 && (
            <>
              {providers.length > 0 && (
                <div className="v-hairline v-hairline--inset16" aria-hidden="true" />
              )}
              <button type="button" className="v-row" onClick={onOpenYaml}>
                <span className="v-row__body">
                  <span className="v-row__title v-ellipsis">自建单节点</span>
                  <span className="v-row__sub tnum v-ellipsis">
                    {`${inlineCount} 节点 · 随 `}
                    <span className="mono">vane.yaml</span>
                    {' 加密同步'}
                  </span>
                </span>
                <span className="v-row__trail">
                  <span>
                    {'编辑 '}
                    <span className="mono">vane.yaml</span>
                  </span>
                  <ChevronRight />
                </span>
              </button>
            </>
          )}

          {(providers.length > 0 || totalInlineNodes > 0) && (
            <div className="v-hairline v-hairline--inset16" aria-hidden="true" />
          )}
          <button
            type="button"
            className="v-row v-row--action"
            disabled={!connected}
            onClick={openAddProviderSheet}
          >
            <span>+ 添加订阅源</span>
          </button>
        </div>
      </section>

      {/* Group 2: 网络与系统 */}
      <section className="v-group-block" aria-label="网络与系统">
        <SectionHeader title="网络与系统" />

        <div className="v-surface">
          <button
            type="button"
            className="v-row"
            onClick={() => {
              setPortText(String(activeMixedPort));
              setAllowLan(activeAllowLan);
              setPortSheetOpen(true);
            }}
          >
            <span className="v-row__body">
              <span className="v-row__title">本地混合端口</span>
            </span>
            <span className="v-row__trail tnum">
              <span>{`${activeMixedPort} · ${activeAllowLan ? '允许局域网' : '仅本机'}`}</span>
              <ChevronRight />
            </span>
          </button>

          <div className="v-hairline v-hairline--inset16" aria-hidden="true" />

          <div className="v-row v-row--static">
            <div className="v-row__body">
              <div className="v-row__title">开机自动启动</div>
              <div className="v-row__sub">登录后静默驻留托盘并对齐系统代理</div>
            </div>
            <div className="v-row__trail">
              <VaneSwitch
                checked={autoStart}
                ariaLabel="开机自动启动"
                onChange={onAutoStartChange}
              />
            </div>
          </div>

          <div className="v-hairline v-hairline--inset16" aria-hidden="true" />

          <button
            type="button"
            className="v-row"
            onClick={() => setServiceSheetOpen(true)}
          >
            <span className="v-row__body">
              <span className="v-row__title">Windows 后台服务</span>
            </span>
            <span className="v-row__trail">
              <span>{serviceStatusLabel}</span>
              <ChevronRight />
            </span>
          </button>

          <div className="v-hairline v-hairline--inset16" aria-hidden="true" />

          <button
            type="button"
            className="v-row"
            disabled={!connected || exemptingUwp}
            onClick={() => void handleExemptUwp()}
          >
            <span className="v-row__body">
              <span className="v-row__title">UWP 应用回环豁免</span>
            </span>
            <span className="v-row__trail tnum">
              <span>
                {exemptingUwp
                  ? '豁免中…'
                  : uwp.exempted > 0
                    ? `已豁免 ${uwp.exempted} 项`
                    : '一键豁免'}
              </span>
              <ChevronRight />
            </span>
          </button>

          <div className="v-hairline v-hairline--inset16" aria-hidden="true" />

          <button
            type="button"
            className="v-row v-row--action"
            disabled={!connected || flushingDns}
            onClick={() => void handleFlushDns()}
          >
            <span>{flushingDns ? '正在清空 DNS 与 Fake-IP 缓存…' : '清空 DNS 与 Fake-IP 缓存'}</span>
          </button>
        </div>
      </section>

      {/* Group 3: 同步与配置 */}
      <section className="v-group-block" aria-label="同步与配置">
        <SectionHeader title="同步与配置" />

        <div className="v-surface">
          <button
            type="button"
            className="v-row"
            onClick={() => setSyncSheetOpen(true)}
          >
            <span className="v-row__body">
              <span className="v-row__title">WebDAV 加密同步</span>
            </span>
            <span className="v-row__trail">
              <span>{syncTrailLabel}</span>
              <ChevronRight />
            </span>
          </button>

          <div className="v-hairline v-hairline--inset16" aria-hidden="true" />

          <button type="button" className="v-row" onClick={onOpenYaml}>
            <span className="v-row__body">
              <span className="v-row__title">
                <span className="mono">vane.yaml</span> 配置文件
              </span>
            </span>
            <span className="v-row__trail tnum">
              <span>{`${snapshot?.routes.length ?? 0} 条规则`}</span>
              <ChevronRight />
            </span>
          </button>

          <div className="v-hairline v-hairline--inset16" aria-hidden="true" />

          <button
            type="button"
            className="v-row"
            disabled={!connected}
            onClick={() => {
              setMigratePreview(null);
              setMigrateOpen(true);
            }}
          >
            <span className="v-row__body">
              <span className="v-row__title">从 Vane v1 导入配置</span>
            </span>
            <span className="v-row__trail">
              <span>迁移向导</span>
              <ChevronRight />
            </span>
          </button>

          <div className="v-hairline v-hairline--inset16" aria-hidden="true" />

          <div className="v-row v-row--static">
            <div className="v-row__body">
              <div className="v-row__title">MCP 允许写操作</div>
              <div className="v-row__sub">所有对外输出始终强制脱敏</div>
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

          <div className="v-hairline v-hairline--inset16" aria-hidden="true" />

          <div className="v-row v-row--static">
            <div className="v-row__body">
              <div className="v-row__title">外观主题</div>
            </div>
            <div style={{ width: '150px', flexShrink: 0 }}>
              <Segmented<ThemePref>
                size="sm"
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

      <footer className="v-version-footer">
        {`Vane ${snapshot?.version || '2.0.0'}  ·  本地端口 ${activeMixedPort}${
          snapshot?.hostNet?.tailscaleActive ? '  ·  Tailscale 已协同旁路' : ''
        }`}
      </footer>

      {/* SlideSheet 1: Add / Edit Provider */}
      <SlideSheet
        open={providerSheet.open}
        title={providerSheet.editing ? '编辑订阅源' : '添加订阅源'}
        subtitle={
          providerSheet.editing
            ? providerSheet.redactedOrigin || '更新订阅链接、名称或刷新周期'
            : '支持 Clash、分享链接与 sing-box 订阅'
        }
        width={420}
        closeVariant="cancel"
        onClose={() => setProviderSheet((prev) => ({ ...prev, open: false }))}
        footer={
          <button
            type="submit"
            form="vane-provider-sheet-form"
            className="v-primary-btn"
            style={{ width: '100%' }}
            disabled={!connected || providerSheet.saving || !providerSheet.form.url.trim()}
          >
            {providerSheet.saving ? '正在保存并更新…' : '保存并更新'}
          </button>
        }
      >
        <form
          id="vane-provider-sheet-form"
          onSubmit={(e) => void handleSaveProviderSheet(e)}
          style={{ display: 'flex', flexDirection: 'column', gap: 14 }}
        >
          <label className="v-field">
            <span className="v-field__label">订阅链接 URL</span>
            <input
              type="url"
              className={`v-slot-input ${isPureAscii(providerSheet.form.url) ? 'mono' : ''}`}
              style={{ paddingInline: 14, textOverflow: 'ellipsis' }}
              placeholder="https://sub.example.com/subscribe"
              value={providerSheet.form.url}
              onChange={(e) =>
                setProviderSheet((p) => ({
                  ...p,
                  form: { ...p.form, url: e.target.value },
                }))
              }
            />
          </label>

          <div style={{ display: 'grid', gridTemplateColumns: '1fr 120px', gap: 10 }}>
            <label className="v-field">
              <span className="v-field__label">显示名称（留空自动命名）</span>
              <input
                type="text"
                className="v-slot-input"
                placeholder="主力专线"
                value={providerSheet.form.name}
                onChange={(e) =>
                  setProviderSheet((p) => ({
                    ...p,
                    form: { ...p.form, name: e.target.value },
                  }))
                }
              />
            </label>
            <label className="v-field">
              <span className="v-field__label">来源短标</span>
              <input
                type="text"
                className="v-slot-input"
                placeholder="主力"
                value={providerSheet.form.badge}
                onChange={(e) =>
                  setProviderSheet((p) => ({
                    ...p,
                    form: { ...p.form, badge: e.target.value },
                  }))
                }
              />
            </label>
          </div>

          <div className="v-field">
            <span className="v-field__label">自动刷新周期</span>
            <Select
              size="md"
              ariaLabel="自动刷新周期"
              options={UPDATE_OPTIONS}
              value={providerSheet.form.update}
              onChange={(val) =>
                setProviderSheet((p) => ({
                  ...p,
                  form: { ...p.form, update: val },
                }))
              }
            />
          </div>

          {providerSheet.editing && (
            <div className="v-surface">
              <button
                type="button"
                className="v-row"
                disabled={!connected || refreshingId !== null}
                onClick={() => void handleRefreshProviders([providerSheet.form.id])}
              >
                <span className="v-row__body">
                  <span className="v-row__title">
                    {refreshingId === providerSheet.form.id
                      ? '正在刷新此订阅…'
                      : '立即刷新此订阅'}
                  </span>
                </span>
                <span className="v-row__trail">
                  <ChevronRight />
                </span>
              </button>

              <div className="v-hairline" aria-hidden="true" />

              <button
                type="button"
                className="v-row"
                onClick={() => void handleCopyProviderUrlFromSheet()}
              >
                <span className="v-row__body">
                  <span className="v-row__title">复制订阅链接</span>
                </span>
                <span className="v-row__trail">
                  <ChevronRight />
                </span>
              </button>

              <div className="v-hairline" aria-hidden="true" />

              <button
                type="button"
                className="v-row"
                disabled={!connected}
                onClick={() => void handleDeleteProviderFromSheet()}
              >
                <span className="v-row__body">
                  <span className="v-row__title" style={{ color: 'var(--danger)' }}>
                    删除此订阅源
                  </span>
                </span>
              </button>
            </div>
          )}
        </form>
      </SlideSheet>

      {/* SlideSheet 2: Port & LAN */}
      <SlideSheet
        open={portSheetOpen}
        title="本地混合端口"
        subtitle="HTTP / SOCKS5 共用端口 · 自动同步系统代理"
        width={400}
        closeVariant="cancel"
        onClose={() => setPortSheetOpen(false)}
        footer={
          <button
            type="button"
            className="v-primary-btn"
            style={{ width: '100%' }}
            disabled={!connected || savingPort}
            onClick={() => void handleSavePortSheet()}
          >
            {savingPort ? '保存中…' : '保存端口设置'}
          </button>
        }
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          <label className="v-field">
            <span className="v-field__label">混合监听端口（1 - 65535）</span>
            <input
              type="text"
              inputMode="numeric"
              aria-label="本地混合端口"
              className={`v-slot-input ${isPureAscii(portText) ? 'mono' : ''} tnum`}
              placeholder="17890"
              value={portText}
              onChange={(e) => setPortText(e.target.value)}
            />
          </label>

          <div className="v-surface">
            <div className="v-row v-row--static">
              <div className="v-row__body">
                <div className="v-row__title">允许局域网接入</div>
                <div className="v-row__sub">
                  开启后允许同一局域网内的其他设备连接此代理端口
                </div>
              </div>
              <div className="v-row__trail">
                <VaneSwitch
                  checked={allowLan}
                  disabled={!connected}
                  ariaLabel="允许局域网接入"
                  onChange={(next) => setAllowLan(next)}
                />
              </div>
            </div>
          </div>

          <div className="v-field">
            <span className="v-field__label">复制终端代理命令</span>
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, 1fr)', gap: 8 }}>
              <button
                type="button"
                className="v-soft-btn"
                onClick={() => void handleCopyTerminalCmd('powershell', 'PowerShell')}
              >
                PowerShell
              </button>
              <button
                type="button"
                className="v-soft-btn"
                onClick={() => void handleCopyTerminalCmd('cmd', 'CMD')}
              >
                CMD
              </button>
              <button
                type="button"
                className="v-soft-btn"
                onClick={() => void handleCopyTerminalCmd('bash', 'Bash')}
              >
                Bash
              </button>
            </div>
          </div>
        </div>
      </SlideSheet>

      {/* SlideSheet 3: Windows Background Service */}
      <SlideSheet
        open={serviceSheetOpen}
        title="Windows 后台服务"
        subtitle="免 UAC 切换 TUN 虚拟网卡与 UWP 回环豁免"
        width={420}
        headerRight={
          <button
            type="button"
            className="v-text-btn"
            disabled={refreshingSvc}
            onClick={() => void handleRefreshServiceStatus()}
          >
            {refreshingSvc ? '刷新中…' : '刷新状态'}
          </button>
        }
        onClose={() => setServiceSheetOpen(false)}
        footer={
          <button
            type="button"
            className="v-primary-btn"
            style={{ width: '100%' }}
            onClick={() => void handleCopyServiceInstall()}
          >
            复制管理员安装命令
          </button>
        }
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          <div className="v-surface">
            <div className="v-row v-row--static">
              <div className="v-row__body">
                <div className="v-row__title">服务标识</div>
              </div>
              <div className="v-row__trail">
                <span className={isPureAscii(svcName) ? 'mono' : ''}>{svcName}</span>
              </div>
            </div>

            <div className="v-hairline" aria-hidden="true" />

            <div className="v-row v-row--static">
              <div className="v-row__body">
                <div className="v-row__title">运行状态</div>
              </div>
              <div className="v-row__trail">
                <span>{serviceStatusLabel}</span>
              </div>
            </div>

            {serviceStatus?.legacyV1Running && (
              <>
                <div className="v-hairline" aria-hidden="true" />
                <div className="v-row v-row--static">
                  <div className="v-row__body">
                    <div className="v-row__title" style={{ color: 'var(--warning)' }}>
                      检测到旧版 VaneService 仍在运行
                    </div>
                    <div className="v-row__sub">
                      执行下方管理员安装命令时将自动平滑停用并接管旧版服务
                    </div>
                  </div>
                </div>
              </>
            )}
          </div>

          <label className="v-field">
            <span className="v-field__label">管理员终端安装命令</span>
            <input
              type="text"
              readOnly
              aria-label="管理员终端安装命令"
              className={`v-slot-input ${isPureAscii(installCmdPreview) ? 'mono' : ''}`}
              style={{ paddingInline: 14, textOverflow: 'ellipsis' }}
              value={installCmdPreview}
            />
          </label>
        </div>
      </SlideSheet>

      {/* SlideSheet 4: WebDAV End-to-End Encrypted Sync */}
      <SlideSheet
        open={syncSheetOpen}
        title="WebDAV 端到端加密同步"
        subtitle="仅加密同步 vane.yaml · 本地端口与缓存不同步"
        width={440}
        closeVariant="cancel"
        onClose={() => setSyncSheetOpen(false)}
        footer={
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8, width: '100%' }}>
            <button
              type="button"
              className="v-primary-btn"
              style={{ width: '100%' }}
              disabled={!connected || syncBusy !== null}
              onClick={() => void handleSaveSyncConfig()}
            >
              {syncBusy === 'save' ? '保存中…' : '保存配置'}
            </button>
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, 1fr)', gap: 8 }}>
              <button
                type="button"
                className="v-soft-btn"
                disabled={!connected || syncBusy !== null}
                onClick={() => void handleTestSync()}
              >
                {syncBusy === 'test' ? '测试中…' : '连接测试'}
              </button>
              <button
                type="button"
                className="v-soft-btn"
                disabled={!connected || syncBusy !== null}
                onClick={() => void handleRunSync('sync', false)}
              >
                {syncBusy === 'sync' ? '同步中…' : '同步'}
              </button>
              <button
                type="button"
                className="v-soft-btn"
                disabled={!connected || syncBusy !== null}
                onClick={() => void handleRunSync('push', false)}
              >
                {syncBusy === 'push' ? '推送中…' : '推送'}
              </button>
              <button
                type="button"
                className="v-soft-btn"
                disabled={!connected || syncBusy !== null}
                onClick={() => void handleRunSync('pull', false)}
              >
                {syncBusy === 'pull' ? '拉取中…' : '拉取'}
              </button>
            </div>
          </div>
        }
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          {conflict && (
            <div
              role="alert"
              style={{
                background: 'var(--warning-soft)',
                borderRadius: 14,
                padding: '12px 14px',
                display: 'flex',
                flexDirection: 'column',
                gap: 10,
              }}
            >
              <div style={{ fontSize: '13.5px', color: 'var(--warning)' }}>
                检测到双端并发修改冲突
              </div>
              <div
                className="tnum"
                style={{
                  fontSize: '12px',
                  color: 'var(--text-secondary)',
                  lineHeight: 1.5,
                }}
              >
                <div>
                  {`远端设备：${conflict.remoteDevice || '未知设备'} · ${formatTimestamp(
                    conflict.remoteUpdatedAt,
                  )}`}
                </div>
                <div>
                  本地摘要{' '}
                  <span className="mono">{conflict.localSha256.slice(0, 10)}</span>
                  {' · 远端摘要 '}
                  <span className="mono">{conflict.remoteSha256.slice(0, 10)}</span>
                </div>
              </div>
              <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 8 }}>
                <button
                  type="button"
                  className="v-soft-btn"
                  disabled={syncBusy !== null}
                  onClick={() => void handleRunSync('push', true)}
                >
                  保留本地推送
                </button>
                <button
                  type="button"
                  className="v-primary-btn"
                  disabled={syncBusy !== null}
                  onClick={() => void handleRunSync('pull', true)}
                >
                  备份 .bak 后拉取
                </button>
              </div>
            </div>
          )}

          <div className="v-surface">
            <div className="v-row v-row--static">
              <div className="v-row__body">
                <div className="v-row__title">自动同步</div>
                <div className="v-row__sub tnum v-ellipsis">
                  {`上次同步：${formatTimestamp(snapshot?.sync.lastSyncAt)}${
                    snapshot?.sync.lastRemoteDevice
                      ? ` · ${snapshot.sync.lastRemoteDevice}`
                      : ''
                  }`}
                </div>
              </div>
              <div className="v-row__trail">
                <VaneSwitch
                  checked={davAutoSync}
                  disabled={!connected}
                  ariaLabel="开启 WebDAV 自动同步"
                  onChange={(next) => void handleToggleAutoSync(next)}
                />
              </div>
            </div>
          </div>

          <label className="v-field">
            <span className="v-field__label">WebDAV 服务器地址</span>
            <input
              type="url"
              className={`v-slot-input ${isPureAscii(davUrl) ? 'mono' : ''}`}
              style={{ paddingInline: 14, textOverflow: 'ellipsis' }}
              placeholder="https://dav.example.com/dav/"
              value={davUrl}
              onChange={(e) => setDavUrl(e.target.value)}
            />
          </label>

          <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10 }}>
            <label className="v-field">
              <span className="v-field__label">用户名</span>
              <input
                type="text"
                className="v-slot-input"
                placeholder="用户名"
                value={davUser}
                onChange={(e) => setDavUser(e.target.value)}
              />
            </label>
            <label className="v-field">
              <span className="v-field__label">远端相对路径</span>
              <input
                type="text"
                className={`v-slot-input ${isPureAscii(davRemotePath) ? 'mono' : ''}`}
                style={{ paddingInline: 14, textOverflow: 'ellipsis' }}
                placeholder="vane/vane.yaml.enc"
                value={davRemotePath}
                onChange={(e) => setDavRemotePath(e.target.value)}
              />
            </label>
          </div>

          <label className="v-field">
            <span className="v-field__label">WebDAV 应用密码（DPAPI 本机密封）</span>
            <input
              type="password"
              className="v-slot-input"
              placeholder={
                snapshot?.sync.hasSecrets ? '已加密保存，留空保持不变' : '输入应用密码'
              }
              value={davPassword}
              onChange={(e) => setDavPassword(e.target.value)}
            />
          </label>

          <label className="v-field">
            <span className="v-field__label">端到端同步主口令（双端一致）</span>
            <input
              type="password"
              className="v-slot-input"
              placeholder={
                snapshot?.sync.hasSecrets
                  ? '已加密保存，留空保持不变'
                  : '输入双端一致的加密主口令'
              }
              value={davPassphrase}
              onChange={(e) => setDavPassphrase(e.target.value)}
            />
          </label>
        </div>
      </SlideSheet>

      {/* SlideSheet 5: Migrate from Vane v1 */}
      <SlideSheet
        open={migrateOpen}
        title="从 Vane v1 导入配置"
        subtitle="转换旧版订阅与分流规则 · 自动生成 .bak 备份"
        width={440}
        closeVariant="cancel"
        onClose={() => setMigrateOpen(false)}
        footer={
          <button
            type="button"
            className="v-primary-btn"
            style={{ width: '100%' }}
            disabled={!connected || !migratePreview || migrateBusy}
            onClick={() => void handleApplyMigrateV1()}
          >
            {migrateBusy && migratePreview ? '正在导入并应用…' : '确认导入并应用'}
          </button>
        }
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          <label className="v-field">
            <span className="v-field__label">
              v1 数据目录（留空默认 %LOCALAPPDATA%\Vane）
            </span>
            <input
              type="text"
              className={`v-slot-input ${isPureAscii(migrateFromDir) ? 'mono' : ''}`}
              style={{ paddingInline: 14, textOverflow: 'ellipsis' }}
              placeholder="%LOCALAPPDATA%\Vane"
              value={migrateFromDir}
              onChange={(e) => setMigrateFromDir(e.target.value)}
            />
          </label>

          <button
            type="button"
            className="v-soft-btn"
            disabled={!connected || migrateBusy}
            onClick={() => void handlePreviewMigrateV1()}
          >
            {migrateBusy && !migratePreview ? '正在解析预览…' : '预览迁移'}
          </button>

          {migratePreview && (
            <>
              <div
                className="tnum"
                style={{ fontSize: '12px', color: 'var(--text-secondary)', padding: '0 2px' }}
              >
                {`已识别 ${migratePreview.report.providersMigrated} 个订阅源 · ${migratePreview.report.inlineNodesAdded} 个自建节点 · ${migratePreview.report.routesMigrated} 条分流规则`}
              </div>
              <textarea
                readOnly
                aria-label="迁移 YAML 预览"
                className={`v-slot-input ${isPureAscii(migratePreview.yaml) ? 'mono' : ''}`}
                style={{
                  height: 220,
                  padding: '10px 12px',
                  resize: 'none',
                  lineHeight: 1.5,
                }}
                value={migratePreview.yaml}
              />
            </>
          )}
        </div>
      </SlideSheet>
    </div>
  );
};
