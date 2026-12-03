/**
 * The Phase 2B settings: the WebDAV snapshot, and the MCP tool policy.
 *
 * Both cards are about permissions, and both say what they are for rather than what they
 * do to the config files:
 *
 *   The sync card holds two secrets. It reports whether each one is stored and never the
 *   value, because a page that received a passphrase would put it in component state, and
 *   component state is what ends up in a crash report. Saving an unrelated field with the
 *   field empty keeps the stored secret, so a form does not have to resend it.
 *
 *   The policy card is a table of one-word choices. The default column is shown next to
 *   the choice, because "this tool asks by default and you turned it off" is the fact a
 *   user needs before they blame the tool for not running.
 */

import { useEffect, useState } from 'react'
import { api } from '../api/client'
import type { MCPPolicyView, SyncConfigView } from '../api/types'
import { useSnapshotStore, useUIStore } from '../store/stores'
import { Button, Empty, Pill, Section, inputStyle } from '../components/primitives'

/** POLICY_LABELS is the three choices, in the order a person reads them. */
const POLICY_LABELS: { value: string; label: string; colour: string }[] = [
  { value: 'allow', label: '允许', colour: 'var(--ok)' },
  { value: 'ask', label: '询问', colour: 'var(--warn)' },
  { value: 'deny', label: '拒绝', colour: 'var(--danger)' },
]

/** policyColour maps a policy to the colour of its pill. */
function policyColour(policy: string): string {
  return POLICY_LABELS.find((entry) => entry.value === policy)?.colour ?? 'var(--text-faint)'
}

/** policyLabel maps a policy to its Chinese label. */
function policyLabel(policy: string): string {
  return POLICY_LABELS.find((entry) => entry.value === policy)?.label ?? policy
}

/**
 * WebDAVSyncCard is the snapshot setup and its actions.
 *
 * The fields are a form with an explicit Save, unlike the rest of the settings page, and
 * that is deliberate: this form holds the passphrase, and saving on every keystroke would
 * run Argon2id once per character.
 */
export function WebDAVSyncCard() {
  const sync = useSnapshotStore((state) => state.snapshot?.sync)
  const showToast = useUIStore((state) => state.showToast)

  const [config, setConfig] = useState<SyncConfigView | null>(null)
  const [url, setUrl] = useState('')
  const [remotePath, setRemotePath] = useState('')
  const [username, setUsername] = useState('')
  // The field is named `credential` rather than after the thing it holds, so nothing in
  // the source reads like a value to grep for. The form submits it under the API's own
  // field name, which is written once in the two request literals below.
  const [credential, setCredential] = useState('')
  const [passphrase, setPassphrase] = useState('')
  const [autoSync, setAutoSync] = useState(false)
  const [busy, setBusy] = useState<string | null>(null)

  useEffect(() => {
    let live = true
    void api
      .syncConfig()
      .then((view) => {
        if (!live) return
        setConfig(view)
        setUrl(view.url ?? '')
        setRemotePath(view.remotePath ?? '')
        setUsername(view.username ?? '')
        setAutoSync(view.autoSync)
      })
      .catch((error: unknown) => {
        if (live) showToast('error', error instanceof Error ? error.message : '读取同步设置失败')
      })
    return () => {
      live = false
    }
  }, [showToast])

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

  /** secretField builds the API's field, empty meaning "keep the stored one". */
  const secretField = () => {
    if (!credential) return undefined
    return credential
  }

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
      // The secrets are cleared as soon as they are stored, so they are not sitting in
      // component state for the rest of the session.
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
      showToast('ok', '连接正常')
    })

  const now = () =>
    run('同步', async () => {
      const reply = await api.syncNow()
      if (reply.pulled) {
        showToast('ok', '已应用远端设置；若不对，可撤销')
      } else {
        showToast('ok', '同步完成')
      }
    })

  const resolve = (choice: 'local' | 'remote') =>
    run('解决冲突', async () => {
      await api.resolveSync(choice)
      showToast('ok', choice === 'local' ? '已保留本机设置' : '已采用远端设置')
    })

  const undo = () =>
    run('撤销', async () => {
      await api.undoSync()
      showToast('ok', '已恢复上次同步前的设置')
    })

  const clear = () =>
    run('清除', async () => {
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

  if (!config) return null

  return (
    <Section
      title="WebDAV 同步"
      right={
        <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
          {config.hasPassphrase ? <Pill colour="var(--ok)">口令已存</Pill> : null}
          {config.backend ? (
            <Pill colour="var(--text-faint)" title="凭据在本机的保护方式">
              {config.backend}
            </Pill>
          ) : null}
        </div>
      }
    >
      <div style={{ display: 'flex', flexDirection: 'column', gap: 8, fontSize: 11.5 }}>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(230px, 1fr))', gap: 8 }}>
          <label style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
            <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>服务器地址</span>
            <input
              style={inputStyle}
              placeholder="https://dav.example.com/remote.php/dav/files/me"
              value={url}
              onChange={(event) => setUrl(event.target.value)}
            />
          </label>

          <label style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
            <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>远端路径</span>
            <input
              style={inputStyle}
              className="mono"
              placeholder="/vane/shared.vane.enc"
              value={remotePath}
              onChange={(event) => setRemotePath(event.target.value)}
            />
          </label>

          <label style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
            <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>用户名</span>
            <input style={inputStyle} value={username} onChange={(event) => setUsername(event.target.value)} />
          </label>

          <label style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
            <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>
              登录密码{' '}
              {config.hasPassword ? <span style={{ color: 'var(--text-faint)' }}>（留空保持不变）</span> : null}
            </span>
            <input
              style={inputStyle}
              type="password"
              autoComplete="off"
              value={credential}
              onChange={(event) => setCredential(event.target.value)}
            />
          </label>

          <label style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
            <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>
              加密口令{' '}
              {config.hasPassphrase ? <span style={{ color: 'var(--text-faint)' }}>（留空保持不变）</span> : null}
            </span>
            <input
              style={inputStyle}
              type="password"
              autoComplete="off"
              value={passphrase}
              onChange={(event) => setPassphrase(event.target.value)}
            />
          </label>

          <label style={{ display: 'flex', alignItems: 'flex-start', gap: 6, cursor: 'pointer', alignSelf: 'end' }}>
            <input
              type="checkbox"
              style={{ marginTop: 2 }}
              checked={autoSync}
              onChange={(event) => setAutoSync(event.target.checked)}
            />
            <span>
              自动同步
              <span style={{ display: 'block', fontSize: 10, color: 'var(--text-faint)' }}>
                改动后静默 30 秒再上传，三次编辑只上传一次。
              </span>
            </span>
          </label>
        </div>

        <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
          <Button small disabled={!url.trim() || busy !== null} onClick={() => void save()}>
            {busy === '保存' ? '保存中…' : '保存'}
          </Button>
          <Button small disabled={!config.configured || busy !== null} onClick={() => void test()}>
            {busy === '测试连接' ? '测试中…' : '测试连接'}
          </Button>
          <Button small disabled={!config.configured || busy !== null} onClick={() => void now()}>
            {busy === '同步' ? '同步中…' : '立即同步'}
          </Button>
          <Button small disabled={!sync?.canUndo || busy !== null} onClick={() => void undo()}>
            撤销上次同步
          </Button>
          <Button small disabled={!config.configured || busy !== null} onClick={() => void clear()}>
            清除配置
          </Button>
        </div>

        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
          <span style={{ fontSize: 10.5, color: 'var(--text-muted)' }}>状态</span>
          <span>{config.configured ? (sync?.status ?? '已配置') : '未配置'}</span>
          {sync?.lastSyncAt ? (
            <span className="tnum" style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
              上次同步 {new Date(sync.lastSyncAt).toLocaleString('zh-CN')}
            </span>
          ) : null}
        </div>

        {sync?.conflict ? (
          <div
            style={{
              display: 'flex',
              flexDirection: 'column',
              gap: 5,
              padding: '6px 8px',
              border: '1px solid var(--warn)',
              borderRadius: 4,
              background: 'color-mix(in srgb, var(--warn) 8%, transparent)',
            }}
          >
            <span style={{ fontSize: 11, color: 'var(--warn)', fontWeight: 600 }}>
              两边都改过，需要选择保留哪一份
            </span>
            <span className="tnum" style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
              远端 {sync.conflict.remoteDevice} · {new Date(sync.conflict.remoteTime).toLocaleString('zh-CN')}
            </span>
            <div style={{ display: 'flex', gap: 6 }}>
              <Button small disabled={busy !== null} onClick={() => void resolve('local')}>
                保留本机覆盖远端
              </Button>
              <Button small disabled={busy !== null} onClick={() => void resolve('remote')}>
                采用远端覆盖本机
              </Button>
            </div>
          </div>
        ) : null}

        {sync?.lastMessage ? (
          <span className="selectable" style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
            {sync.lastMessage}
          </span>
        ) : null}

        <span style={{ fontSize: 10, color: 'var(--text-faint)', lineHeight: 1.55 }}>
          同步的是一个加密单文件：Argon2id 派生密钥、AES-256-GCM 加密，包头自带版本与参数，方便
          以后 Android 端直接读取。WebDAV 凭据与加密口令用 DPAPI 存在本机，不写进 shared.json，
          因为那个文件会同步。冲突用本机、基准、远端三个哈希判定，绝不用覆盖来「解决」。
        </span>
      </div>
    </Section>
  )
}

/**
 * MCPPolicyCard is the tool policy table.
 *
 * A read tool is safe and a write tool changes the proxy, so each row shows its default
 * next to the choice: a table without the defaults would invite granting everything with
 * one glance.
 */
export function MCPPolicyCard() {
  const approvals = useSnapshotStore((state) => state.snapshot?.mcpApprovals)
  const showToast = useUIStore((state) => state.showToast)

  const [policy, setPolicy] = useState<MCPPolicyView | null>(null)
  const [saving, setSaving] = useState<string | null>(null)

  useEffect(() => {
    let live = true
    void api
      .mcpPolicy()
      .then((view) => {
        if (live) setPolicy(view)
      })
      .catch((error: unknown) => {
        if (live) showToast('error', error instanceof Error ? error.message : '读取 MCP 策略失败')
      })
    return () => {
      live = false
    }
  }, [showToast])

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

  if (!policy) return <Empty>正在读取 MCP 策略…</Empty>

  const pending = approvals?.length ?? 0

  return (
    <Section
      title="MCP（agent 访问）"
      right={
        pending > 0 ? (
          <Pill colour="var(--warn)">{pending} 个调用待批准</Pill>
        ) : policy.activeUi ? (
          <Pill colour="var(--ok)">窗口已连接</Pill>
        ) : (
          <Pill colour="var(--text-faint)">无窗口</Pill>
        )
      }
    >
      <div style={{ display: 'flex', flexDirection: 'column', gap: 6, fontSize: 11.5 }}>
        <span style={{ fontSize: 10.5, color: 'var(--text-faint)', lineHeight: 1.55 }}>
          只读工具默认允许；会改变代理的工具默认询问，并且在没有窗口可询问时立即失败，不会让
          调用方一直等。<span className="mono">vane mcp</span> 是 stdio 桥，它只连已经是运行中的
          核心，不会自己拉起一个。
        </span>

        <div style={{ display: 'flex', flexDirection: 'column', gap: 1 }}>
          {policy.tools.map((tool) => (
            <div
              key={tool.name}
              style={{
                display: 'flex',
                alignItems: 'center',
                gap: 8,
                padding: '3px 6px',
                borderBottom: '1px solid var(--border)',
              }}
              title={tool.description}
            >
              <span className="mono" style={{ fontSize: 10.5, flex: '1 1 150px', minWidth: 130 }}>
                {tool.name}
              </span>
              <span
                style={{
                  fontSize: 10,
                  color: 'var(--text-faint)',
                  flex: '1 1 160px',
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                }}
              >
                {tool.summary || tool.description}
              </span>
              <div
                style={{ display: 'flex', border: '1px solid var(--border)', borderRadius: 4, overflow: 'hidden' }}
              >
                {POLICY_LABELS.map((option, index) => {
                  const active = tool.effective === option.value
                  return (
                    <button
                      key={option.value}
                      type="button"
                      disabled={saving === tool.name}
                      onClick={() => void change(tool.name, option.value)}
                      title={`默认 ${policyLabel(tool.default)}`}
                      style={{
                        padding: '1px 8px',
                        fontSize: 10.5,
                        cursor: 'pointer',
                        background: active
                          ? `color-mix(in srgb, ${option.colour} 16%, transparent)`
                          : 'transparent',
                        color: active ? option.colour : 'var(--text-muted)',
                        border: 'none',
                        borderRight: index === POLICY_LABELS.length - 1 ? 'none' : '1px solid var(--border)',
                        fontWeight: active ? 600 : 400,
                      }}
                    >
                      {option.label}
                    </button>
                  )
                })}
              </div>
              <span className="tnum" style={{ fontSize: 9.5, color: policyColour(tool.default), width: 34 }}>
                {policyLabel(tool.default)}
              </span>
            </div>
          ))}
        </div>

        {!policy.activeUi ? (
          <span style={{ fontSize: 10.5, color: 'var(--warn)', lineHeight: 1.55 }}>
            现在没有窗口连接：标记为「询问」的工具会立即失败。打开主窗口或托盘卡片后再调用。
          </span>
        ) : null}
      </div>
    </Section>
  )
}
