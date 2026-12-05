/**
 * Cloud WebDAV Sync & MCP tool permission grouped settings.
 */

import { useCallback, useEffect, useMemo, useState } from 'react'
import { AlertTriangle, Bot, Cloud, Lock, RefreshCw, Trash2, Undo2 } from 'lucide-react'
import { api } from '../api/client'
import type { MCPPolicyView, SyncConfigView } from '../api/types'
import { useSnapshotStore, useUIStore } from '../store/stores'
import {
  Button,
  ConfirmDialog,
  Empty,
  EmptyState,
  Pill,
  SearchInput,
  SegmentedControl,
  SettingGroup,
  SettingRow,
  Switch,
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

  const now = () =>
    run('同步', async () => {
      const reply = await api.syncNow()
      showToast('ok', reply.pulled ? '已拉取远端配置（如有误可随时撤销）' : '同步完成')
    })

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
              <Pill colour="var(--ok)" icon={<Lock size={10} />}>
                口令已加密保存
              </Pill>
            ) : null}
            {config.backend ? <Pill title="凭据在本机的保护方式">{config.backend}</Pill> : null}
          </div>
        }
      >
        <SettingRow label="WebDAV 服务器地址" hint="例如 Nextcloud / Alist / 坚果云 WebDAV 根目录">
          <input
            className="v-input"
            style={{ width: 320 }}
            placeholder="https://dav.example.com/remote.php/dav/files/me"
            value={url}
            onChange={(event) => setUrl(event.target.value)}
          />
        </SettingRow>

        <SettingRow label="远端文件路径">
          <input
            className="v-input mono"
            style={{ width: 320 }}
            placeholder="/vane/shared.vane.enc"
            value={remotePath}
            onChange={(event) => setRemotePath(event.target.value)}
          />
        </SettingRow>

        <SettingRow label="用户名">
          <input
            className="v-input"
            style={{ width: 240 }}
            value={username}
            onChange={(event) => setUsername(event.target.value)}
          />
        </SettingRow>

        <SettingRow
          label="登录密码"
          badge={config.hasPassword ? <Pill colour="var(--ok)">已存储 · 留空不改</Pill> : undefined}
        >
          <input
            className="v-input"
            style={{ width: 240 }}
            type="password"
            autoComplete="off"
            placeholder={config.hasPassword ? '••••••••' : '输入 WebDAV 密码'}
            value={credential}
            onChange={(event) => setCredential(event.target.value)}
          />
        </SettingRow>

        <SettingRow
          label="端到端加密口令"
          badge={config.hasPassphrase ? <Pill colour="var(--ok)">已存储 · 留空不改</Pill> : undefined}
          hint="所有设备需填写相同口令以加解密配置"
        >
          <input
            className="v-input"
            style={{ width: 240 }}
            type="password"
            autoComplete="off"
            placeholder={config.hasPassphrase ? '••••••••' : '用于加密配置快照'}
            value={passphrase}
            onChange={(event) => setPassphrase(event.target.value)}
          />
        </SettingRow>

        <SettingRow label="自动同步" hint="改动后静默 30 秒自动上传">
          <Switch checked={autoSync} onChange={setAutoSync} ariaLabel="自动同步" />
        </SettingRow>
      </SettingGroup>

      <SettingGroup
        title="同步操作与状态"
        right={
          sync?.lastSyncAt ? (
            <span className="tnum" style={{ fontSize: 11.5, color: 'var(--text-faint)' }}>
              上次同步：{new Date(sync.lastSyncAt).toLocaleString('zh-CN')}
            </span>
          ) : undefined
        }
      >
        <SettingRow
          label={config.configured ? (sync?.status ?? '已配置') : '未配置'}
          hint={sync?.lastMessage || '保存配置后可先测试连接，再手动或自动同步'}
        >
          <div style={{ display: 'flex', alignItems: 'center', gap: 7, flexWrap: 'wrap' }}>
            <Button small disabled={!url.trim() || busy !== null} loading={busy === '保存'} onClick={() => void save()}>
              保存设置
            </Button>
            <Button small disabled={(!config.configured && !url.trim()) || busy !== null} loading={busy === '测试连接'} onClick={() => void test()}>
              测试连接
            </Button>
            <Button small variant="primary" disabled={!config.configured || busy !== null} loading={busy === '同步'} onClick={() => void now()}>
              <RefreshCw size={12} />
              立即同步
            </Button>
            {sync?.canUndo ? (
              <Button small disabled={busy !== null} onClick={() => void undo()}>
                <Undo2 size={12} />
                撤销上次
              </Button>
            ) : null}
            {config.configured ? (
              <Button small variant="danger" disabled={busy !== null} onClick={() => setConfirmClear(true)}>
                <Trash2 size={12} />
                清除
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
        {tools.map((tool) => (
          <div
            key={tool.name}
            title={tool.description}
            className="v-group-row v-group-row-interactive"
            style={{
              display: 'grid',
              gridTemplateColumns: 'minmax(150px, 1fr) minmax(160px, 1.3fr) auto 46px',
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
            <SegmentedControl
              small
              value={tool.effective}
              options={POLICY_LABELS.map((p) => ({ value: p.value, label: p.label }))}
              disabled={saving === tool.name}
              onChange={(val) => void change(tool.name, val)}
            />
            <span
              style={{
                fontSize: 11,
                textAlign: 'right',
                color: policyColour(tool.default),
                fontWeight: 500,
              }}
            >
              {policyLabel(tool.default)}
            </span>
          </div>
        ))}
      </SettingGroup>
    </div>
  )
}
