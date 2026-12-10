/**
 * Cloud WebDAV Sync & MCP tool permission grouped settings.
 */

import { useCallback, useEffect, useMemo, useState } from 'react'
import { AlertTriangle, Bot, Cloud, Download, Lock, RefreshCw, RotateCcw, Trash2, Undo2, Upload } from 'lucide-react'
import { api } from '../api/client'
import type { MCPPolicyView, SyncConfigView, SyncRestoreMode, SyncRestorePreview } from '../api/types'
import { useSnapshotStore, useUIStore } from '../store/stores'
import {
  Button,
  ConfirmDialog,
  Empty,
  EmptyState,
  Modal,
  Pill,
  SearchInput,
  SecretInput,
  SegmentedControl,
  SettingGroup,
  SettingRow,
  Switch,
  formatRelativeTime,
} from '../components/primitives'

const POLICY_LABELS: { value: string; label: string; colour: string }[] = [
  { value: 'allow', label: '允许', colour: 'var(--ok)' },
  { value: 'ask', label: '询问', colour: 'var(--warn)' },
  { value: 'deny', label: '拒绝', colour: 'var(--danger)' },
]

function policyColour(policy: string): string {
  return POLICY_LABELS.find((entry) => entry.value === policy)?.colour ?? 'var(--text-faint)'
}

function policyLabel(policy: string): string {
  return POLICY_LABELS.find((entry) => entry.value === policy)?.label ?? policy
}

const SYNC_STATUS_META: Record<string, { label: string; colour?: string }> = {
  'not-configured': { label: '未配置' },
  idle: { label: '已同步', colour: 'var(--ok)' },
  syncing: { label: '同步中…', colour: 'var(--accent)' },
  pushed: { label: '已备份至云端', colour: 'var(--ok)' },
  pulled: { label: '已从云端同步', colour: 'var(--ok)' },
  conflict: { label: '存在同步冲突', colour: 'var(--warn)' },
  error: { label: '同步异常', colour: 'var(--danger)' },
}

function formatBackendLabel(backend: string): string {
  switch (backend.toLowerCase()) {
    case 'dpapi':
      return 'Windows 凭据加密'
    case 'keystore':
      return '系统密钥库加密'
    case 'file':
      return '本地文件加密'
    default:
      return backend
  }
}

const DIFF_SECTION_LABEL: Record<string, string> = {
  provider: '订阅源',
  route: '路由组',
  ruleset: '规则集',
  routing_mode: '路由模式',
  general: '通用偏好',
}

const DIFF_KIND_META: Record<string, { label: string; colour: string }> = {
  added: { label: '云端新增', colour: 'var(--ok)' },
  changed: { label: '差异', colour: 'var(--warn)' },
  removed: { label: '仅本机有', colour: 'var(--danger)' },
}

export function WebDAVSyncCard() {
  const sync = useSnapshotStore((state) => state.snapshot?.sync)
  const showToast = useUIStore((state) => state.showToast)

  const [config, setConfig] = useState<SyncConfigView | null>(null)
  const [url, setUrl] = useState('')
  const [remotePath, setRemotePath] = useState('')
  const [username, setUsername] = useState('')
  const [credential, setCredential] = useState('')
  const [passphrase, setPassphrase] = useState('')
  const [autoSync, setAutoSync] = useState(false)
  const [busy, setBusy] = useState<string | null>(null)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [confirmClear, setConfirmClear] = useState(false)
  const [restorePreview, setRestorePreview] = useState<SyncRestorePreview | null>(null)
  const [nowTick, setNowTick] = useState(() => Date.now())

  useEffect(() => {
    if (!sync?.lastSyncAt) return
    const timer = window.setInterval(() => setNowTick(Date.now()), 30_000)
    return () => window.clearInterval(timer)
  }, [sync?.lastSyncAt])

  const loadConfig = useCallback(async () => {
    setLoadError(null)
    try {
      const view = await api.syncConfig()
      setConfig(view)
      setUrl(view.url ?? '')
      setRemotePath(view.remotePath ?? '')
      setUsername(view.username ?? '')
      setAutoSync(view.autoSync)
    } catch (error: unknown) {
      setLoadError(error instanceof Error ? error.message : '读取同步设置失败')
    }
  }, [])

  useEffect(() => {
    void loadConfig()
  }, [loadConfig])

  const run = async (label: string, action: () => Promise<void>) => {
    setBusy(label)
    try {
      await action()
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : `${label}失败`)
    } finally {
      setBusy(null)
    }
  }

  const secretField = () => (credential ? credential : undefined)

  const save = () =>
    run('保存', async () => {
      const view = await api.saveSyncConfig({
        url: url.trim(),
        remotePath: remotePath.trim(),
        username: username.trim(),
        password: secretField(),
        passphrase: passphrase || undefined,
        autoSync,
      })
      setConfig(view)
      setCredential('')
      setPassphrase('')
      showToast('ok', '已保存同步设置')
    })

  const test = () =>
    run('测试连接', async () => {
      await api.testSync({
        url: url.trim(),
        remotePath: remotePath.trim(),
        username: username.trim(),
        password: secretField(),
        passphrase: passphrase || undefined,
      })
      showToast('ok', 'WebDAV 连接测试通过')
    })

  const backup = () =>
    run('备份', async () => {
      await api.syncBackup()
      showToast('ok', '已将本机配置加密备份到云端')
    })

  const openRestore = () =>
    run('检查云端差异', async () => {
      const preview = await api.syncPreview()
      setRestorePreview(preview)
    })

  const restore = (mode: SyncRestoreMode) =>
    run(mode === 'merge' ? '兼容恢复' : '覆盖恢复', async () => {
      await api.syncRestore(mode)
      setRestorePreview(null)
      showToast(
        'ok',
        mode === 'merge' ? '已按兼容模式合并恢复云端配置' : '已用云端备份覆盖本机配置',
        { label: '撤销', onClick: () => void undo() },
      )
    })

  const toggleAutoSync = async (next: boolean) => {
    const prev = config?.autoSync ?? autoSync
    setAutoSync(next)
    if (!config?.configured) return
    await run('自动同步', async () => {
      try {
        const view = await api.saveSyncConfig({
          url: config.url ?? url.trim(),
          remotePath: config.remotePath ?? remotePath.trim(),
          username: config.username ?? username.trim(),
          autoSync: next,
        })
        setConfig(view)
        showToast('ok', next ? '已开启自动同步' : '已关闭自动同步')
      } catch (error) {
        setAutoSync(prev)
        throw error
      }
    })
  }

  const resolve = (choice: 'local' | 'remote') =>
    run('解决冲突', async () => {
      await api.resolveSync(choice)
      showToast('ok', choice === 'local' ? '已保留本机设置并覆盖远端' : '已采用远端设置')
    })

  const undo = () =>
    run('撤销', async () => {
      await api.undoSync()
      showToast('ok', '已恢复上次同步前的配置')
    })

  const clear = () => {
    setConfirmClear(false)
    void run('清除', async () => {
      await api.clearSyncConfig()
      setConfig({
        configured: false,
        autoSync: false,
        hasPassword: false,
        hasPassphrase: false,
        backend: config?.backend ?? '',
      })
      setUrl('')
      setRemotePath('')
      setUsername('')
      setCredential('')
      setPassphrase('')
      setAutoSync(false)
      showToast('ok', '已清除同步设置')
    })
  }

  if (!config) {
    return loadError ? (
      <div className="v-surface">
        <EmptyState
          icon={<Cloud size={18} />}
          title="读取云同步设置失败"
          description={loadError}
          action={
            <Button small variant="primary" onClick={() => void loadConfig()}>
              <RefreshCw size={12} />
              重试
            </Button>
          }
        />
      </div>
    ) : (
      <Empty>正在读取云同步设置…</Empty>
    )
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 20 }}>
      <SettingGroup
        title="WebDAV 端到端加密同步"
        subtitle="将订阅与通用偏好加密打包为单文件，在多台电脑与手机间安全同步"
        right={
          <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
            {config.hasPassphrase ? (
              <Pill
                colour="var(--ok)"
                icon={<Lock size={10} />}
                title={config.backend ? `本机凭据保护方式：${formatBackendLabel(config.backend)}` : undefined}
              >
                口令已加密保存
              </Pill>
            ) : null}
            {config.backend && !config.hasPassphrase ? (
              <Pill title="凭据在本机的保护方式">{formatBackendLabel(config.backend)}</Pill>
            ) : null}
          </div>
        }
      >
        <SettingRow label="WebDAV 服务器地址" hint="支持 Nextcloud / Alist / 坚果云等 WebDAV 服务">
          <input
            className="v-input"
            style={{ width: 288 }}
            placeholder="https://dav.example.com/remote.php/dav/files/me"
            value={url}
            onChange={(event) => setUrl(event.target.value)}
          />
        </SettingRow>

        <SettingRow label="远端文件路径">
          <input
            className="v-input mono"
            style={{ width: 288 }}
            placeholder="/vane/shared.vane.enc"
            value={remotePath}
            onChange={(event) => setRemotePath(event.target.value)}
          />
        </SettingRow>

        <SettingRow label="用户名">
          <input
            className="v-input"
            style={{ width: 288 }}
            value={username}
            onChange={(event) => setUsername(event.target.value)}
          />
        </SettingRow>

        <SettingRow
          label="登录密码"
          badge={config.hasPassword ? <Pill colour="var(--ok)">已存储 · 留空不改</Pill> : undefined}
        >
          <SecretInput
            containerStyle={{ width: 288 }}
            autoComplete="off"
            placeholder={config.hasPassword ? '留空保持当前密码不变' : '输入 WebDAV 密码'}
            value={credential}
            onChange={(event) => setCredential(event.target.value)}
          />
        </SettingRow>

        <SettingRow
          label="端到端加密口令"
          badge={config.hasPassphrase ? <Pill colour="var(--ok)">已存储 · 留空不改</Pill> : undefined}
          hint="所有设备需填写相同口令以加解密配置"
        >
          <SecretInput
            containerStyle={{ width: 288 }}
            autoComplete="off"
            placeholder={config.hasPassphrase ? '留空保持当前口令不变' : '用于加密配置快照'}
            value={passphrase}
            onChange={(event) => setPassphrase(event.target.value)}
          />
        </SettingRow>

        <SettingRow
          label="自动同步"
          hint={
            config.configured
              ? '改动后静默 30 秒自动上传（切换立即生效）'
              : '保存同步设置后生效（改动后静默 30 秒自动上传）'
          }
        >
          <Switch checked={autoSync} disabled={busy !== null} onChange={(next) => void toggleAutoSync(next)} ariaLabel="自动同步" />
        </SettingRow>
      </SettingGroup>

      <SettingGroup
        title="备份与恢复"
        right={
          sync?.lastSyncAt ? (
            <span
              className="tnum"
              title={new Date(sync.lastSyncAt).toLocaleString('zh-CN')}
              style={{ fontSize: 11.5, color: 'var(--text-faint)' }}
            >
              上次操作：{formatRelativeTime(sync.lastSyncAt, nowTick)}
            </span>
          ) : undefined
        }
      >
        <SettingRow
          label="连接与保存"
          hint="修改服务器地址、账号或加密口令后先保存或测试连接"
        >
          <div style={{ display: 'flex', alignItems: 'center', gap: 7 }}>
            <Button small disabled={!url.trim() || busy !== null} loading={busy === '保存'} onClick={() => void save()}>
              保存设置
            </Button>
            <Button small disabled={!url.trim() || busy !== null} loading={busy === '测试连接'} onClick={() => void test()}>
              测试连接
            </Button>
            {config.configured ? (
              <Button small variant="ghost" disabled={busy !== null} onClick={() => setConfirmClear(true)} title="清除本机同步配置">
                <Trash2 size={12} style={{ color: 'var(--danger)' }} />
                <span style={{ color: 'var(--danger)' }}>清除配置</span>
              </Button>
            ) : null}
          </div>
        </SettingRow>
        <SettingRow
          label={config.configured ? (SYNC_STATUS_META[sync?.status ?? '']?.label ?? '已配置') : '未配置'}
          badge={
            config.configured && SYNC_STATUS_META[sync?.status ?? '']?.colour ? (
              <Pill colour={SYNC_STATUS_META[sync?.status ?? '']!.colour}>
                {sync?.status === 'conflict' ? '需处理' : sync?.status === 'error' ? '异常' : '正常'}
              </Pill>
            ) : undefined
          }
          hint={sync?.lastMessage || '备份仅上传本机配置，恢复前可先对比云端与本机差异'}
        >
          <div style={{ display: 'flex', alignItems: 'center', gap: 7 }}>
            <Button small variant="primary" disabled={!config.configured || busy !== null} loading={busy === '备份'} onClick={() => void backup()}>
              <Upload size={12} />
              备份到云端
            </Button>
            <Button small disabled={!config.configured || busy !== null} loading={busy === '检查云端差异'} onClick={() => void openRestore()}>
              <Download size={12} />
              从云端恢复
            </Button>
            {sync?.canUndo ? (
              <Button small disabled={busy !== null} onClick={() => void undo()}>
                <Undo2 size={12} />
                撤销恢复
              </Button>
            ) : null}
          </div>
        </SettingRow>
      </SettingGroup>

      {sync?.conflict ? (
        <div
          style={{
            display: 'flex',
            flexDirection: 'column',
            gap: 8,
            padding: '12px 14px',
            borderRadius: 11,
            border: '1px solid color-mix(in srgb, var(--warn) 45%, transparent)',
            background: 'var(--warn-soft)',
          }}
        >
          <div style={{ display: 'flex', alignItems: 'center', gap: 7, fontSize: 12.5, color: 'var(--warn)', fontWeight: 600 }}>
            <AlertTriangle size={14} />
            检测到本机与远端同时被修改，请选择保留哪一份配置
          </div>
          <span className="tnum" style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>
            远端来源：{sync.conflict.remoteDevice} · {new Date(sync.conflict.remoteTime).toLocaleString('zh-CN')}
          </span>
          <div style={{ display: 'flex', gap: 8 }}>
            <Button small disabled={busy !== null} onClick={() => void resolve('local')}>
              保留本机覆盖远端
            </Button>
            <Button small variant="primary" disabled={busy !== null} onClick={() => void resolve('remote')}>
              采用远端覆盖本机
            </Button>
          </div>
        </div>
      ) : null}

      <Modal
        open={restorePreview !== null}
        onClose={() => {
          if (busy === null) setRestorePreview(null)
        }}
        title="从云端备份恢复"
        width={620}
        footer={
          restorePreview?.found ? (
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', width: '100%', gap: 8, flexWrap: 'wrap' }}>
              <Button small disabled={busy !== null} onClick={() => setRestorePreview(null)}>
                取消
              </Button>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <Button
                  small
                  variant="danger"
                  disabled={busy !== null}
                  loading={busy === '覆盖恢复'}
                  onClick={() => void restore('overwrite')}
                >
                  覆盖恢复
                </Button>
                <Button
                  small
                  variant="primary"
                  disabled={busy !== null}
                  loading={busy === '兼容恢复'}
                  onClick={() => void restore('merge')}
                >
                  兼容合并恢复
                </Button>
              </div>
            </div>
          ) : (
            <Button small onClick={() => setRestorePreview(null)}>
              关闭
            </Button>
          )
        }
      >
        {restorePreview ? (
          !restorePreview.found ? (
            <Empty>云端尚无备份文件，请先点击「备份到云端」。</Empty>
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, flexWrap: 'wrap' }}>
                <span className="tnum" style={{ fontSize: 12, color: 'var(--text-muted)' }}>
                  备份来源：{restorePreview.remoteDevice || '未知设备'}
                  {restorePreview.remoteTime ? ` · ${new Date(restorePreview.remoteTime).toLocaleString('zh-CN')}` : ''}
                </span>
                <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                  {restorePreview.same ? (
                    <Pill colour="var(--ok)">与本机当前配置完全一致</Pill>
                  ) : (
                    <>
                      {restorePreview.summary.added > 0 ? <Pill colour="var(--ok)">+{restorePreview.summary.added} 云端新增</Pill> : null}
                      {restorePreview.summary.changed > 0 ? <Pill colour="var(--warn)">~{restorePreview.summary.changed} 差异</Pill> : null}
                      {restorePreview.summary.removed > 0 ? <Pill colour="var(--danger)">-{restorePreview.summary.removed} 仅本机有</Pill> : null}
                    </>
                  )}
                </div>
              </div>

              <div
                style={{
                  fontSize: 11.5,
                  color: 'var(--text-muted)',
                  padding: '8px 10px',
                  borderRadius: 8,
                  background: 'var(--surface-raised)',
                  border: '1px solid var(--border)',
                  lineHeight: 1.55,
                }}
              >
                <div><strong>兼容恢复（合并）</strong>：保留本机独有的订阅源、分组与规则，将云端新增与差异规则合入本机。</div>
                <div><strong>覆盖恢复</strong>：用云端备份完整替换本机共享配置（仍可通过「撤销上次恢复」回退）。</div>
              </div>

              {restorePreview.items.length > 0 ? (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 7, maxHeight: 300, overflowY: 'auto', paddingRight: 2 }}>
                  {restorePreview.items.map((item, idx) => {
                    const meta = DIFF_KIND_META[item.kind] ?? { label: item.kind, colour: 'var(--text-muted)' }
                    return (
                      <div
                        key={`${item.section}:${item.name}:${idx}`}
                        style={{
                          padding: '8px 10px',
                          borderRadius: 8,
                          border: '1px solid var(--border)',
                          background: 'var(--bg)',
                          display: 'flex',
                          flexDirection: 'column',
                          gap: 4,
                        }}
                      >
                        <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                          <Pill>{DIFF_SECTION_LABEL[item.section] ?? item.section}</Pill>
                          <Pill colour={meta.colour}>{meta.label}</Pill>
                          <strong style={{ fontSize: 12.5, color: 'var(--text)' }}>{item.name}</strong>
                        </div>
                        {item.localSummary ? (
                          <div style={{ fontSize: 11.5, color: 'var(--text-faint)' }}>本机：{item.localSummary}</div>
                        ) : null}
                        {item.remoteSummary ? (
                          <div style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>云端：{item.remoteSummary}</div>
                        ) : null}
                      </div>
                    )
                  })}
                </div>
              ) : null}
            </div>
          )
        ) : null}
      </Modal>

      <ConfirmDialog
        open={confirmClear}
        title="清除同步配置"
        message="确定清除本机保存的 WebDAV 地址、账号和加密口令吗？云端已上传的加密文件不会被删除。"
        confirmLabel="清除"
        onCancel={() => setConfirmClear(false)}
        onConfirm={clear}
      />
    </div>
  )
}

export function MCPPolicyCard() {
  const approvals = useSnapshotStore((state) => state.snapshot?.mcpApprovals)
  const showToast = useUIStore((state) => state.showToast)

  const [policy, setPolicy] = useState<MCPPolicyView | null>(null)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [saving, setSaving] = useState<string | null>(null)
  const [query, setQuery] = useState('')

  const loadPolicy = useCallback(async () => {
    setLoadError(null)
    try {
      setPolicy(await api.mcpPolicy())
    } catch (error: unknown) {
      setLoadError(error instanceof Error ? error.message : '读取 MCP 策略失败')
    }
  }, [])

  useEffect(() => {
    void loadPolicy()
  }, [loadPolicy])

  const change = async (tool: string, value: string) => {
    setSaving(tool)
    try {
      setPolicy(await api.updateMCPPolicy(tool, value))
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '保存失败')
    } finally {
      setSaving(null)
    }
  }

  const tools = useMemo(() => {
    if (!policy) return []
    const needle = query.trim().toLowerCase()
    if (!needle) return policy.tools
    return policy.tools.filter(
      (t) =>
        t.name.toLowerCase().includes(needle) ||
        (t.summary ?? '').toLowerCase().includes(needle) ||
        t.description.toLowerCase().includes(needle),
    )
  }, [policy, query])

  if (!policy) {
    return loadError ? (
      <div className="v-surface">
        <EmptyState
          icon={<Bot size={18} />}
          title="读取 MCP 策略失败"
          description={loadError}
          action={
            <Button small variant="primary" onClick={() => void loadPolicy()}>
              <RefreshCw size={12} />
              重试
            </Button>
          }
        />
      </div>
    ) : (
      <Empty>正在读取 MCP 策略…</Empty>
    )
  }

  const pending = approvals?.length ?? 0
  const overriddenTools = policy.tools.filter((t) => t.effective !== t.default)

  const resetAllDefaults = async () => {
    if (overriddenTools.length === 0 || saving !== null) return
    setSaving('__all__')
    try {
      let latest = policy
      for (const t of overriddenTools) {
        latest = await api.updateMCPPolicy(t.name, t.default)
      }
      setPolicy(latest)
      showToast('ok', `已将 ${overriddenTools.length} 项工具恢复默认策略`)
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '恢复默认失败')
    } finally {
      setSaving(null)
    }
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap' }}>
        <SearchInput
          compact
          value={query}
          onChange={setQuery}
          placeholder="搜索 MCP 工具名称或说明…"
          style={{ width: 260 }}
        />
        <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
          {overriddenTools.length > 0 ? (
            <Button
              small
              loading={saving === '__all__'}
              disabled={saving !== null}
              onClick={() => void resetAllDefaults()}
              title="将所有已自定义的工具恢复为默认审批策略"
            >
              <RotateCcw size={12} />
              恢复默认 · {overriddenTools.length}
            </Button>
          ) : null}
          {pending > 0 ? (
            <Pill colour="var(--warn)">{pending} 个待审批</Pill>
          ) : policy.activeUi ? (
            <Pill colour="var(--ok)">窗口在线 · 可弹窗审批</Pill>
          ) : (
            <Pill colour="var(--text-faint)">无活跃窗口</Pill>
          )}
        </div>
      </div>

      <SettingGroup
        title="MCP 智能体工具权限"
        subtitle="控制外部 AI Agent 通过 vane mcp 调用内核接口时的审批策略（只读默认允许，变更操作默认询问）"
      >
        <div
          className="v-sticky-header"
          style={{
            top: -20,
            zIndex: 3,
            display: 'grid',
            gridTemplateColumns: 'minmax(150px, 0.85fr) minmax(240px, 2fr) 168px',
            gap: 12,
            padding: '8px 16px',
            borderBottom: '1px solid var(--border)',
            background: 'var(--surface-raised)',
            fontSize: 11,
            fontWeight: 600,
            color: 'var(--text-faint)',
          }}
        >
          <span>工具标识</span>
          <span>作用说明</span>
          <span style={{ textAlign: 'right' }}>审批策略</span>
        </div>
        {tools.map((tool) => {
          const overridden = tool.effective !== tool.default
          return (
            <div
              key={tool.name}
              title={tool.summary || tool.description}
              className="v-group-row v-group-row-interactive"
              style={{
                display: 'grid',
                gridTemplateColumns: 'minmax(150px, 0.85fr) minmax(240px, 2fr) 168px',
                gap: 12,
              }}
            >
              <span
                className="mono"
                title={tool.name}
                style={{
                  fontSize: 12,
                  fontWeight: 550,
                  color: 'var(--text)',
                  minWidth: 0,
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                }}
              >
                {tool.name}
              </span>
              <span
                style={{
                  fontSize: 12,
                  color: 'var(--text-muted)',
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                }}
              >
                {tool.summary || tool.description}
              </span>
              <div style={{ display: 'inline-flex', alignItems: 'center', justifyContent: 'flex-end', gap: 6 }}>
                <span style={{ width: 24, height: 24, display: 'inline-flex', alignItems: 'center', justifyContent: 'center', flex: 'none' }}>
                  {overridden ? (
                    <button
                      type="button"
                      disabled={saving !== null}
                      aria-label={`恢复默认策略（${policyLabel(tool.default)}）`}
                      title={`已偏离默认 · 点击恢复为「${policyLabel(tool.default)}」`}
                      onClick={() => void change(tool.name, tool.default)}
                      style={{
                        width: 24,
                        height: 24,
                        display: 'inline-flex',
                        alignItems: 'center',
                        justifyContent: 'center',
                        border: 'none',
                        borderRadius: 6,
                        color: policyColour(tool.default),
                        cursor: 'pointer',
                      }}
                      className="v-hover-transparent"
                    >
                      <RotateCcw size={12} />
                    </button>
                  ) : null}
                </span>
                <SegmentedControl
                  small
                  value={tool.effective}
                  options={POLICY_LABELS.map((p) => ({ value: p.value, label: p.label }))}
                  disabled={saving === tool.name || saving === '__all__'}
                  onChange={(val) => void change(tool.name, val)}
                />
              </div>
            </div>
          )
        })}
      </SettingGroup>
    </div>
  )
}
