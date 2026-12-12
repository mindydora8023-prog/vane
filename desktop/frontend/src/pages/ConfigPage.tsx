import React, { useEffect, useState } from 'react';
import { backend } from '../bridge';
import {
  IconButton,
  Modal,
  MoreMenu,
  Segmented,
  Select,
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
} from '../types';
import {
  formatBytes,
  formatExpiryDays,
  formatTimestamp,
  formatUsagePercent,
  redactUrlToOrigin,
} from '../utils/format';

const UPDATE_OPTIONS: SelectOption[] = [
  { value: '', label: '手动更新' },
  { value: '6h', label: '每 6 小时' },
  { value: '12h', label: '每 12 小时' },
  { value: '24h', label: '每 24 小时' },
  { value: '72h', label: '每 72 小时' },
];

export const ConfigPage: React.FC<{
  snapshot?: SnapshotView;
  connected: boolean;
  themePref: ThemePref;
  autoStart: boolean;
  uwp: UWPStatus;
  onSnapshot: (next: SnapshotView) => void;
  onThemeChange: (pref: ThemePref) => void;
  onAutoStartChange: (enabled: boolean) => void;
  onUwpChange: (next: UWPStatus) => void;
  onOpenYaml: () => void;
  onToast: (msg: string, isError?: boolean) => void;
}> = ({
  snapshot,
  connected,
  themePref,
  autoStart,
  uwp,
  onSnapshot,
  onThemeChange,
  onAutoStartChange,
  onUwpChange,
  onOpenYaml,
  onToast,
}) => {
  const providers = snapshot?.providers ?? [];
  const inlineCount = (snapshot?.config?.nodes ?? []).filter((n) => n.enabled !== false).length;

  // Provider Add/Edit Modal state
  const [providerModal, setProviderModal] = useState<{ open: boolean; editing: boolean; form: ProviderInput }>({
    open: false,
    editing: false,
    form: { id: '', name: '', badge: '', url: '', enabled: true, update: '24h' },
  });
  const [refreshingId, setRefreshingId] = useState<string | null>(null);

  // WebDAV Sync state
  const [davUrl, setDavUrl] = useState<string>(snapshot?.local.webdav.url || snapshot?.sync.baseUrl || '');
  const [davUser, setDavUser] = useState<string>(snapshot?.local.webdav.username || snapshot?.sync.username || '');
  const [davRemotePath, setDavRemotePath] = useState<string>(snapshot?.sync.remotePath || 'vane/vane.yaml.enc');
  const [davPassword, setDavPassword] = useState<string>('');
  const [davPassphrase, setDavPassphrase] = useState<string>('');
  const [davAutoSync, setDavAutoSync] = useState<boolean>(snapshot?.local.webdav.autoSync ?? false);
  const [syncBusy, setSyncBusy] = useState<string | null>(null);
  const [conflict, setConflict] = useState<ConflictError | null>(null);

  // Port & LAN state
  const [portText, setPortText] = useState<string>(String(snapshot?.local.mixedPort ?? 17890));
  const [allowLan, setAllowLan] = useState<boolean>(snapshot?.local.allowLan ?? false);
  const [flushingDns, setFlushingDns] = useState<boolean>(false);
  const [exemptingUwp, setExemptingUwp] = useState<boolean>(false);

  // Migrate v1 Preview Modal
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
    setDavAutoSync(snapshot.local.webdav.autoSync);
  }, [snapshot?.local.mixedPort, snapshot?.local.allowLan, snapshot?.local.webdav.autoSync]);

  // --- Provider handlers ---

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

  const handleChangeProviderUpdate = async (p: ProviderView, nextUpdate: string) => {
    if (!connected) return;
    try {
      const updated = await backend.upsertProvider({
        id: p.id,
        name: p.name,
        badge: p.badge,
        url: p.url,
        enabled: p.enabled,
        update: nextUpdate,
      });
      onSnapshot(updated);
      onToast(`已更新「${p.name}」刷新周期`);
    } catch (err) {
      onToast(`更新周期失败：${err instanceof Error ? err.message : String(err)}`, true);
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

  const handleRemoveProvider = async (p: ProviderView) => {
    if (!connected) return;
    try {
      const updated = await backend.removeProvider(p.id);
      onSnapshot(updated);
      onToast(`已移除订阅源「${p.name}」`);
    } catch (err) {
      onToast(`删除订阅失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  const handleSaveProviderModal = async (e: React.FormEvent) => {
    e.preventDefault();
    const f = providerModal.form;
    if (!f.id.trim() || !f.url.trim()) {
      onToast('请填写订阅标识 ID 与订阅链接 URL', true);
      return;
    }
    try {
      const updated = await backend.upsertProvider(f);
      onSnapshot(updated);
      setProviderModal((prev) => ({ ...prev, open: false }));
      onToast(providerModal.editing ? '已更新订阅源配置' : '已新增订阅源并保留注释');
    } catch (err) {
      onToast(`保存订阅失败：${err instanceof Error ? err.message : String(err)}`, true);
    }
  };

  // --- WebDAV Sync handlers ---

  const handleSaveSyncConfig = async () => {
    if (!davUrl.trim()) {
      onToast('请输入 WebDAV 服务器地址', true);
      return;
    }
    setSyncBusy('save');
    try {
      const updated = await backend.configureSync({
        baseUrl: davUrl.trim(),
        remotePath: davRemotePath.trim(),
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

  // --- Platform & System handlers ---

  const handleApplyPortLan = async (nextLan?: boolean) => {
    const parsed = Number.parseInt(portText, 10);
    if (!Number.isInteger(parsed) || parsed < 1 || parsed > 65535) {
      onToast('端口号需在 1–65535 之间', true);
      return;
    }
    const targetLan = nextLan !== undefined ? nextLan : allowLan;
    try {
      const updated = await backend.setLocalPortAndLan(parsed, targetLan);
      setAllowLan(targetLan);
      onSnapshot(updated);
      onToast(`监听端口已应用为 ${parsed}${targetLan ? '（允许局域网）' : ''}`);
    } catch (err) {
      onToast(`修改端口失败：${err instanceof Error ? err.message : String(err)}`, true);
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

  const handleExemptUwp = async () => {
    if (!connected || exemptingUwp) return;
    setExemptingUwp(true);
    try {
      const count = await backend.exemptAllUWP();
      const latest = await backend.getUWPStatus();
      onUwpChange(latest);
      onToast(count > 0 ? `已新增豁免 ${count} 个 UWP 应用容器` : '所有 UWP 应用均已在豁免列表中');
    } catch (err) {
      onToast(`UWP 回环豁免失败：${err instanceof Error ? err.message : String(err)}`, true);
    } finally {
      setExemptingUwp(false);
    }
  };

  const handlePreviewMigrateV1 = async () => {
    setMigrateBusy(true);
    try {
      const res = await backend.migrateV1(migrateFromDir, false);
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
      const res = await backend.migrateV1(migrateFromDir, true);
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

  return (
    <div className="v-config-scroll">
      {/* 1. Node Source Management */}
      <section className="v-card v-group-card">
        <div className="v-group-header">
          <div>
            <h2 className="v-section-title" style={{ display: 'inline', marginRight: 8 }}>
              节点源管理
            </h2>
            <span style={{ fontSize: '11.5px', color: 'var(--text-muted)' }} className="tnum">
              {providers.length} 个订阅源 · {inlineCount} 个自建单节点
            </span>
          </div>
          <div className="v-group-header__actions">
            <button
              type="button"
              className="v-btn v-ctl--sm"
              disabled={!connected || refreshingId !== null || providers.length === 0}
              onClick={() => void handleRefreshProviders([])}
            >
              <span className="v-text-cap">{refreshingId === '__all__' ? '刷新中…' : '刷新全部'}</span>
            </button>
            <button
              type="button"
              className="v-btn v-ctl--sm"
              disabled={!connected}
              onClick={() =>
                setProviderModal({
                  open: true,
                  editing: false,
                  form: { id: '', name: '', badge: '', url: '', enabled: true, update: '24h' },
                })
              }
            >
              <span className="v-text-cap">新增订阅</span>
            </button>
            <button type="button" className="v-btn v-ctl--sm" onClick={onOpenYaml}>
              <span className="v-text-cap">编辑 vane.yaml</span>
            </button>
          </div>
        </div>

        {providers.length === 0 ? (
          <div className="v-empty">尚未添加远程订阅源，点击右上角「新增订阅」或直接编辑 vane.yaml</div>
        ) : (
          <div className="v-provider-grid">
            {providers.map((p) => {
              const originOnly = redactUrlToOrigin(p.url, p.redactedUrl);
              const usedBytes = (p.usage?.upload ?? 0) + (p.usage?.download ?? 0);
              const totalBytes = p.usage?.total ?? 0;
              const pct = formatUsagePercent(usedBytes, totalBytes);
              const expiry = formatExpiryDays(p.usage?.expire ?? 0);

              return (
                <div key={p.id} className={`v-provider-card ${p.enabled ? '' : 'is-disabled'}`}>
                  <div className="v-provider-card__top">
                    <div className="v-provider-card__title">
                      <span className="v-ellipsis">{p.name}</span>
                      <span className="v-badge">{p.badge}</span>
                      <span className="v-badge tnum">{p.nodeCount} 节点</span>
                    </div>
                    <VaneSwitch
                      checked={p.enabled}
                      disabled={!connected}
                      ariaLabel={`启用订阅源 ${p.name}`}
                      onChange={(next) => void handleToggleProvider(p, next)}
                    />
                  </div>

                  {/* Redacted scheme://host ONLY + 28x28 copy icon button */}
                  <div className="v-provider-card__host-row">
                    <span className="mono v-ellipsis" title="已自动脱敏隐藏路径与订阅凭证">
                      {originOnly}
                    </span>
                    <IconButton
                      size="sm"
                      title={`复制 ${p.name} 订阅链接`}
                      onClick={() => {
                        void backend
                          .copyProviderURL(p.id, p.url)
                          .then(() => onToast(`已复制「${p.name}」订阅链接`))
                          .catch((err) =>
                            onToast(`复制失败：${err instanceof Error ? err.message : String(err)}`, true),
                          );
                      }}
                    >
                      <svg className="v-svg" width="16" height="16" viewBox="0 0 16 16" fill="none">
                        <rect x="5.5" y="5.5" width="7.5" height="7.5" rx="1.5" stroke="currentColor" strokeWidth="1.4" />
                        <path
                          d="M10.5 5.5V4C10.5 3.17 9.83 2.5 9 2.5H4C3.17 2.5 2.5 3.17 2.5 4V9C2.5 9.83 3.17 10.5 4 10.5H5.5"
                          stroke="currentColor"
                          strokeWidth="1.4"
                        />
                      </svg>
                    </IconButton>
                  </div>

                  {/* Fixed-structure usage & expiry block (zero float tails; no alarm text when disabled!) */}
                  <div className="v-usage-block">
                    <div className="v-progress-track">
                      <div
                        className="v-progress-fill"
                        style={{ width: `${totalBytes > 0 ? pct.ratio : 0}%` }}
                      />
                    </div>
                    <div className="v-usage-meta tnum">
                      {!p.enabled ? (
                        <span>已停用 · 本地节点缓存保留</span>
                      ) : p.lastError ? (
                        <span className="v-ellipsis" style={{ color: 'var(--lat-warn)' }} title={p.lastError}>
                          刷新异常，已沿用本地缓存
                        </span>
                      ) : totalBytes > 0 ? (
                        <span>
                          {formatBytes(usedBytes)} / {formatBytes(totalBytes)} ({pct.label})
                        </span>
                      ) : (
                        <span>未返回配额头 · 本地缓存正常</span>
                      )}
                      <span>{expiry}</span>
                    </div>
                  </div>

                  {/* Single-line zero-wrap 28px footer */}
                  <div className="v-provider-card__footer">
                    <Select
                      size="sm"
                      ariaLabel={`${p.name} 自动刷新周期`}
                      options={UPDATE_OPTIONS}
                      value={p.update || ''}
                      disabled={!connected}
                      onChange={(next) => void handleChangeProviderUpdate(p, next)}
                    />
                    <button
                      type="button"
                      className="v-btn v-ctl--sm"
                      disabled={!connected || refreshingId !== null}
                      onClick={() => void handleRefreshProviders([p.id])}
                    >
                      <span className="v-text-cap">{refreshingId === p.id ? '刷新中…' : '立即刷新'}</span>
                    </button>
                    <MoreMenu
                      size="sm"
                      title={`订阅源操作 ${p.name}`}
                      items={[
                        {
                          key: 'edit',
                          label: '编辑订阅信息',
                          disabled: !connected,
                          onClick: () =>
                            setProviderModal({
                              open: true,
                              editing: true,
                              form: {
                                id: p.id,
                                name: p.name,
                                badge: p.badge,
                                url: p.url,
                                enabled: p.enabled,
                                update: p.update || '',
                              },
                            }),
                        },
                        {
                          key: 'delete',
                          label: '删除订阅源',
                          danger: true,
                          disabled: !connected,
                          onClick: () => void handleRemoveProvider(p),
                        },
                      ]}
                    />
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </section>

      {/* 2. WebDAV End-to-End Encrypted Sync */}
      <section className="v-card v-group-card">
        <div className="v-group-header">
          <div>
            <h2 className="v-section-title" style={{ display: 'inline', marginRight: 8 }}>
              WebDAV 端到端加密同步
            </h2>
            <span style={{ fontSize: '11.5px', color: 'var(--text-muted)' }}>
              仅加密同步 vane.yaml（本地端口、缓存与运行态永不上传）
            </span>
          </div>
          <div className="v-group-header__actions">
            <span style={{ fontSize: '11.5px', color: 'var(--text-secondary)' }}>自动同步</span>
            <VaneSwitch
              checked={davAutoSync}
              disabled={!connected}
              ariaLabel="开启 WebDAV 自动同步"
              onChange={setDavAutoSync}
            />
          </div>
        </div>

        <div className="v-sync-body">
          {conflict && (
            <div className="v-conflict-box" role="alert">
              <div>
                <strong>检测到双端配置并发冲突</strong>
                <div style={{ fontSize: '11.5px', marginTop: 2 }} className="tnum">
                  远端设备：{conflict.remoteDevice || '未知设备'} · 更新时间：
                  {formatTimestamp(conflict.remoteUpdatedAt)} · 本地校验{' '}
                  <span className="mono">{conflict.localSha256.slice(0, 10)}</span> vs 远端{' '}
                  <span className="mono">{conflict.remoteSha256.slice(0, 10)}</span>
                </div>
              </div>
              <div className="v-conflict-box__actions">
                <button
                  type="button"
                  className="v-btn v-ctl--sm"
                  disabled={syncBusy !== null}
                  onClick={() => void handleRunSync('push', true)}
                >
                  <span className="v-text-cap">保留本地推送</span>
                </button>
                <button
                  type="button"
                  className="v-btn v-btn--primary v-ctl--sm"
                  disabled={syncBusy !== null}
                  onClick={() => void handleRunSync('pull', true)}
                >
                  <span className="v-text-cap">备份 .bak 后拉取远端</span>
                </button>
              </div>
            </div>
          )}

          <div className="v-sync-grid">
            <label className="v-field">
              <span className="v-field__label">WebDAV 地址</span>
              <input
                type="url"
                className="v-input v-ctl--md mono"
                placeholder="https://dav.example.com/dav/"
                value={davUrl}
                onChange={(e) => setDavUrl(e.target.value)}
              />
            </label>
            <label className="v-field">
              <span className="v-field__label">账号 / 远端相对路径</span>
              <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 6 }}>
                <input
                  type="text"
                  className="v-input v-ctl--md"
                  placeholder="用户名"
                  value={davUser}
                  onChange={(e) => setDavUser(e.target.value)}
                />
                <input
                  type="text"
                  className="v-input v-ctl--md mono"
                  placeholder="vane/vane.yaml.enc"
                  value={davRemotePath}
                  onChange={(e) => setDavRemotePath(e.target.value)}
                />
              </div>
            </label>
            <label className="v-field">
              <span className="v-field__label">WebDAV 应用密码（密封于 DPAPI）</span>
              <input
                type="password"
                className="v-input v-ctl--md"
                placeholder={snapshot?.sync.hasSecrets ? '已加密保存，留空保持不变' : '输入应用密码'}
                value={davPassword}
                onChange={(e) => setDavPassword(e.target.value)}
              />
            </label>
            <label className="v-field">
              <span className="v-field__label">端到端同步主口令（Argon2id + AES-256-GCM）</span>
              <input
                type="password"
                className="v-input v-ctl--md"
                placeholder={snapshot?.sync.hasSecrets ? '已加密保存，留空保持不变' : '双端一致的加密主口令'}
                value={davPassphrase}
                onChange={(e) => setDavPassphrase(e.target.value)}
              />
            </label>
          </div>

          <div className="v-sync-actions">
            <span style={{ fontSize: '11.5px', color: 'var(--text-muted)' }} className="tnum">
              上次同步：{formatTimestamp(snapshot?.sync.lastSyncAt)}
              {snapshot?.sync.lastRemoteDevice ? ` · 来自 ${snapshot.sync.lastRemoteDevice}` : ''}
            </span>

            <div className="v-sync-btn-row">
              <button
                type="button"
                className="v-btn v-ctl--sm"
                disabled={!connected || syncBusy !== null}
                onClick={() => void handleSaveSyncConfig()}
              >
                <span className="v-text-cap">保存配置</span>
              </button>
              <button
                type="button"
                className="v-btn v-ctl--sm"
                disabled={!connected || syncBusy !== null}
                onClick={() => void handleTestSync()}
              >
                <span className="v-text-cap">连接测试</span>
              </button>
              <button
                type="button"
                className="v-btn v-ctl--sm"
                disabled={!connected || syncBusy !== null}
                onClick={() => void handleRunSync('sync', false)}
              >
                <span className="v-text-cap">{syncBusy === 'sync' ? '同步中…' : '同步'}</span>
              </button>
              <button
                type="button"
                className="v-btn v-ctl--sm"
                disabled={!connected || syncBusy !== null}
                onClick={() => void handleRunSync('push', false)}
              >
                <span className="v-text-cap">推送</span>
              </button>
              <button
                type="button"
                className="v-btn v-ctl--sm"
                disabled={!connected || syncBusy !== null}
                onClick={() => void handleRunSync('pull', false)}
              >
                <span className="v-text-cap">拉取</span>
              </button>
            </div>
          </div>
        </div>
      </section>

      {/* 3. Platform & System Settings */}
      <section className="v-card v-group-card">
        <div className="v-group-header">
          <h2 className="v-section-title">平台与系统设置</h2>
          {snapshot?.hostNet.tailscaleActive && (
            <span className="v-badge v-badge--accent">
              已协同本机 Tailscale 路由排除
            </span>
          )}
        </div>

        <div className="v-group-row">
          <div className="v-group-row__info">
            <span className="v-group-row__label">本地混合代理端口与局域网共享</span>
            <span className="v-group-row__desc">
              单端口承载 HTTP 与 SOCKS5，变更后自动同步当前会话 WinINet 系统代理
            </span>
          </div>
          <div className="v-group-row__controls">
            <input
              type="text"
              inputMode="numeric"
              aria-label="本地混合端口"
              className="v-input v-ctl--sm mono tnum"
              style={{ width: 76 }}
              value={portText}
              onChange={(e) => setPortText(e.target.value)}
            />
            <button
              type="button"
              className="v-btn v-ctl--sm"
              disabled={!connected}
              onClick={() => void handleApplyPortLan()}
            >
              <span className="v-text-cap">应用端口</span>
            </button>
            <span style={{ fontSize: '12px', color: 'var(--text-secondary)', marginLeft: 4 }}>允许局域网</span>
            <VaneSwitch
              checked={allowLan}
              disabled={!connected}
              ariaLabel="允许局域网设备接入"
              onChange={(next) => void handleApplyPortLan(next)}
            />
          </div>
        </div>

        <div className="v-group-row">
          <div className="v-group-row__info">
            <span className="v-group-row__label">界面外观与云母主题</span>
            <span className="v-group-row__desc">联动 Windows 11 原生 Mica 背景材质与系统托盘深浅色菜单</span>
          </div>
          <div className="v-group-row__controls">
            <Segmented
              size="sm"
              ariaLabel="界面主题切换"
              value={themePref}
              onChange={onThemeChange}
              options={[
                { value: 'system', label: '跟随系统' },
                { value: 'light', label: '浅色' },
                { value: 'dark', label: '深色' },
              ]}
            />
          </div>
        </div>

        <div className="v-group-row">
          <div className="v-group-row__info">
            <span className="v-group-row__label">登录静默驻留托盘自启</span>
            <span className="v-group-row__desc">
              随 Windows 登录后台以 <span className="mono">--minimized</span> 启动并自动幂等对齐系统代理
            </span>
          </div>
          <div className="v-group-row__controls">
            <VaneSwitch
              checked={autoStart}
              ariaLabel="开机静默入托盘自启"
              onChange={onAutoStartChange}
            />
          </div>
        </div>

        <div className="v-group-row">
          <div className="v-group-row__info">
            <span className="v-group-row__label">MCP 允许写操作</span>
            <span className="v-group-row__desc">
              静态策略开关：关闭时 <span className="mono">vane mcp</span> 仅提供强制脱敏只读查询
            </span>
          </div>
          <div className="v-group-row__controls">
            <VaneSwitch
              checked={snapshot?.local.mcpAllowWrite ?? false}
              disabled={!connected}
              ariaLabel="MCP 允许结构化写操作"
              onChange={async (next) => {
                try {
                  const updated = await backend.setMCPAllowWrite(next);
                  onSnapshot(updated);
                  onToast(next ? '已允许 MCP 结构化写操作（输出仍强制脱敏）' : '已切换 MCP 为严格只读模式');
                } catch (err) {
                  onToast(`更新 MCP 策略失败：${err instanceof Error ? err.message : String(err)}`, true);
                }
              }}
            />
          </div>
        </div>

        <div className="v-group-row">
          <div className="v-group-row__info">
            <span className="v-group-row__label">系统网络缓存、UWP 回环与旧版迁移</span>
            <span className="v-group-row__desc tnum">
              UWP 已豁免 {uwp.exempted} / {uwp.total} 个应用容器 · 支持一键清理 Fake-IP 缓存与 v1 导入
            </span>
          </div>
          <div className="v-group-row__controls">
            <button
              type="button"
              className="v-btn v-ctl--sm"
              disabled={!connected || flushingDns}
              onClick={() => void handleFlushDns()}
            >
              <span className="v-text-cap">{flushingDns ? '清空中…' : '清空 DNS 缓存'}</span>
            </button>
            <button
              type="button"
              className="v-btn v-ctl--sm"
              disabled={!connected || exemptingUwp}
              onClick={() => void handleExemptUwp()}
            >
              <span className="v-text-cap">{exemptingUwp ? '豁免中…' : 'UWP 回环豁免'}</span>
            </button>
            <button
              type="button"
              className="v-btn v-ctl--sm"
              disabled={!connected}
              onClick={() => {
                setMigratePreview(null);
                setMigrateOpen(true);
              }}
            >
              <span className="v-text-cap">从 v1 导入</span>
            </button>
          </div>
        </div>
      </section>

      {/* Add / Edit Provider Modal */}
      <Modal
        open={providerModal.open}
        title={providerModal.editing ? '编辑节点订阅源' : '新增节点订阅源'}
        onClose={() => setProviderModal((prev) => ({ ...prev, open: false }))}
        width={420}
      >
        <form style={{ display: 'flex', flexDirection: 'column', gap: 10 }} onSubmit={handleSaveProviderModal}>
          <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 8 }}>
            <label className="v-field">
              <span className="v-field__label">唯一标识 ID（英文/数字）</span>
              <input
                type="text"
                disabled={providerModal.editing}
                className="v-input v-ctl--md mono"
                placeholder="main"
                value={providerModal.form.id}
                onChange={(e) =>
                  setProviderModal((p) => ({ ...p, form: { ...p.form, id: e.target.value } }))
                }
              />
            </label>
            <label className="v-field">
              <span className="v-field__label">来源短标（2–4 字）</span>
              <input
                type="text"
                className="v-input v-ctl--md"
                placeholder="主力"
                value={providerModal.form.badge}
                onChange={(e) =>
                  setProviderModal((p) => ({ ...p, form: { ...p.form, badge: e.target.value } }))
                }
              />
            </label>
          </div>

          <label className="v-field">
            <span className="v-field__label">显示名称</span>
            <input
              type="text"
              className="v-input v-ctl--md"
              placeholder="主力 IEPL 专线"
              value={providerModal.form.name}
              onChange={(e) =>
                setProviderModal((p) => ({ ...p, form: { ...p.form, name: e.target.value } }))
              }
            />
          </label>

          <label className="v-field">
            <span className="v-field__label">订阅链接 URL（支持 Clash YAML / 分享链接 / sing-box JSON）</span>
            <input
              type="url"
              className="v-input v-ctl--md mono"
              placeholder="https://..."
              value={providerModal.form.url}
              onChange={(e) =>
                setProviderModal((p) => ({ ...p, form: { ...p.form, url: e.target.value } }))
              }
            />
          </label>

          <label className="v-field">
            <span className="v-field__label">自动刷新周期</span>
            <Select
              size="md"
              ariaLabel="自动刷新周期"
              options={UPDATE_OPTIONS}
              value={providerModal.form.update}
              onChange={(val) =>
                setProviderModal((p) => ({ ...p, form: { ...p.form, update: val } }))
              }
            />
          </label>

          <div className="v-modal__footer">
            <button
              type="button"
              className="v-btn v-ctl--sm"
              onClick={() => setProviderModal((prev) => ({ ...prev, open: false }))}
            >
              <span className="v-text-cap">取消</span>
            </button>
            <button type="submit" className="v-btn v-btn--primary v-ctl--sm">
              <span className="v-text-cap">保注释保存</span>
            </button>
          </div>
        </form>
      </Modal>

      {/* Migrate v1 Preview Modal */}
      <Modal
        open={migrateOpen}
        title="从 Vane v1 导入订阅与分流规则"
        onClose={() => setMigrateOpen(false)}
        width={480}
      >
        <div className="v-field">
          <span className="v-field__label">v1 数据目录（留空自动读取默认 %LOCALAPPDATA%\Vane）</span>
          <div style={{ display: 'flex', gap: 6 }}>
            <input
              type="text"
              className="v-input v-ctl--sm mono"
              placeholder="%LOCALAPPDATA%\Vane"
              value={migrateFromDir}
              onChange={(e) => setMigrateFromDir(e.target.value)}
            />
            <button
              type="button"
              className="v-btn v-ctl--sm"
              disabled={migrateBusy}
              onClick={() => void handlePreviewMigrateV1()}
            >
              <span className="v-text-cap">{migrateBusy ? '解析中…' : '生成预览'}</span>
            </button>
          </div>
        </div>

        {migratePreview && (
          <>
            <div style={{ fontSize: '12px', color: 'var(--text-secondary)' }} className="tnum">
              解析结果：订阅源 {migratePreview.report.providersMigrated} 个 · 自建节点{' '}
              {migratePreview.report.inlineNodesAdded} 个 · 分流规则 {migratePreview.report.routesMigrated} 条
            </div>
            <textarea
              readOnly
              className="v-input mono"
              style={{ height: 180, padding: 8, resize: 'none', lineHeight: 1.45 }}
              value={migratePreview.yaml}
            />
          </>
        )}

        <div className="v-modal__footer">
          <button type="button" className="v-btn v-ctl--sm" onClick={() => setMigrateOpen(false)}>
            <span className="v-text-cap">关闭</span>
          </button>
          <button
            type="button"
            className="v-btn v-btn--primary v-ctl--sm"
            disabled={!migratePreview || migrateBusy}
            onClick={() => void handleApplyMigrateV1()}
          >
            <span className="v-text-cap">备份 .bak 并应用导入</span>
          </button>
        </div>
      </Modal>
    </div>
  );
};
