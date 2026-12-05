/**
 * Providers: where nodes come from.
 *
 * One input, because the user has one thing in their clipboard: a subscription URL or
 * a pile of node links. Guessing which is which is the app's job, not a choice to put
 * in a dropdown before the user has pasted anything.
 *
 * Nothing here parses a proxy protocol. The core hands the links to mihomo's
 * `proxy-providers`, so a new protocol mihomo learns works here without a change.
 */

import { useMemo, useRef, useState } from 'react'
import type { ProviderView } from '../api/types'
import { api } from '../api/client'
import { useSnapshotStore, useUIStore } from '../store/stores'
import {
  Button,
  Empty,
  Pill,
  Section,
  formatBytes,
  formatExpiry,
  inputStyle,
  quotaPercent,
} from '../components/primitives'

/** The schemes that mean "this is a node, not a URL to fetch". */
const NODE_SCHEMES = [
  'vmess://',
  'vless://',
  'trojan://',
  'ss://',
  'ssr://',
  'hysteria://',
  'hysteria2://',
  'hy2://',
  'tuic://',
  'wireguard://',
  'socks5://',
  'http://',
  'https://',
]

/**
 * looksLikeNodes decides between the two kinds of paste.
 *
 * A single `https://` line is a subscription; anything carrying a node scheme is a
 * node list. `ss://` and `trojan://` also start with a scheme, so the node schemes are
 * checked before the URL shape.
 */
function looksLikeNodes(text: string): boolean {
  const lines = text
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean)
  if (lines.length === 0) return false
  if (lines.length > 1) {
    return lines.every((line) => NODE_SCHEMES.some((scheme) => line.toLowerCase().startsWith(scheme)))
  }
  const only = lines[0]!.toLowerCase()
  // A lone line is a subscription when it is plain http(s); every other scheme is a
  // node, because a provider URL that is not http(s) is not fetchable.
  const isNodeScheme = NODE_SCHEMES.some((scheme) => only.startsWith(scheme) && scheme !== 'http://' && scheme !== 'https://')
  return isNodeScheme
}

/** A quota bar: one number that answers "how much is left". */
function QuotaBar({ used, total }: { used: number; total: number }) {
  if (total <= 0) {
    return <span style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>订阅未报告流量</span>
  }
  const percent = quotaPercent(used, total)
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
      <div style={{ height: 4, borderRadius: 2, background: 'var(--surface-hover)', overflow: 'hidden' }}>
        <div
          style={{
            width: `${percent}%`,
            height: '100%',
            background: percent >= 90 ? 'var(--danger)' : percent >= 75 ? 'var(--warn)' : 'var(--accent)',
          }}
        />
      </div>
      <div className="tnum" style={{ display: 'flex', justifyContent: 'space-between', fontSize: 10.5, color: 'var(--text-faint)' }}>
        <span>
          {formatBytes(used)} / {formatBytes(total)}（{percent}%）
        </span>
        <span>剩余 {formatBytes(Math.max(0, total - used))}</span>
      </div>
    </div>
  )
}

export function ProvidersPage() {
  const providers = useSnapshotStore((state) => state.snapshot?.providers ?? [])
  const showToast = useUIStore((state) => state.showToast)

  const [draft, setDraft] = useState('')
  const [name, setName] = useState('')
  const [adding, setAdding] = useState(false)
  const [busy, setBusy] = useState<string | null>(null)

  const kind = useMemo(() => (looksLikeNodes(draft) ? 'inline' : 'subscription'), [draft])
  const lineCount = useMemo(
    () => draft.split(/\r?\n/).filter((line) => line.trim()).length,
    [draft],
  )

  const add = async () => {
    const text = draft.trim()
    if (!text) return
    setAdding(true)
    try {
      const label = name.trim() || (kind === 'subscription' ? '新订阅' : `节点组 ${providers.length + 1}`)
      if (kind === 'subscription') {
        await api.addProvider({ name: label, kind: 'subscription', url: text, enabled: true })
      } else {
        const links = text.split(/\r?\n/).map((line) => line.trim()).filter(Boolean)
        await api.addProvider({ name: label, kind: 'inline', links, enabled: true })
      }
      setDraft('')
      setName('')
      showToast('ok', '已添加 Provider')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '添加失败')
    } finally {
      setAdding(false)
    }
  }

  const fileInput = useRef<HTMLInputElement>(null)

  /** importLocalFile reads a picked file in the webview and hands it to the core. */
  const importLocalFile = async (file: File) => {
    if (file.size > 1 << 20) {
      showToast('error', '文件超过 1 MB 上限')
      return
    }
    if (!/\.(ya?ml|txt)$/i.test(file.name)) {
      showToast('error', '仅支持 .yaml / .yml / .txt')
      return
    }
    setBusy('import')
    try {
      const content = await file.text()
      await api.importProvider({ name: name.trim() || file.name, fileName: file.name, content })
      setName('')
      showToast('ok', '已导入本地节点文件')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '导入失败')
    } finally {
      setBusy(null)
    }
  }

  const act = async (id: string, action: () => Promise<unknown>, ok: string) => {
    setBusy(id)
    try {
      await action()
      showToast('ok', ok)
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '操作失败')
    } finally {
      setBusy(null)
    }
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
      <Section
        title="添加 Provider"
        right={
          <span style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
            {draft.trim() ? (kind === 'subscription' ? '识别为订阅链接' : `识别为 ${lineCount} 个节点`) : '订阅链接或节点链接'}
          </span>
        }
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 7 }}>
          <textarea
            value={draft}
            onChange={(event) => setDraft(event.target.value)}
            placeholder={'https://example.com/api/v1/client/subscribe?token=…\n或粘贴 vmess:// / vless:// / trojan:// / ss:// 等节点链接，每行一个'}
            rows={4}
            spellCheck={false}
            className="selectable"
            style={{ ...inputStyle, resize: 'vertical', fontFamily: 'var(--font-mono)', fontSize: 11.5, lineHeight: 1.5 }}
          />
          <div style={{ display: 'flex', alignItems: 'center', gap: 7 }}>
            <input
              style={{ ...inputStyle, flex: '0 1 220px' }}
              placeholder="名称（可留空）"
              value={name}
              onChange={(event) => setName(event.target.value)}
            />
            <Button variant="primary" disabled={!draft.trim() || adding} onClick={() => void add()}>
              {adding ? '添加中…' : '添加'}
            </Button>
            <Button disabled={busy === 'import'} onClick={() => fileInput.current?.click()}>
              {busy === 'import' ? '导入中…' : '导入本地文件'}
            </Button>
            <input
              ref={fileInput}
              type="file"
              accept=".yaml,.yml,.txt"
              style={{ display: 'none' }}
              onChange={(event) => {
                const file = event.target.files?.[0]
                event.target.value = ''
                if (file) void importLocalFile(file)
              }}
            />
            <span style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
              支持 .yaml/.yml/.txt（Clash 配置或纯 proxies 文件，≤1 MB）
            </span>
          </div>
        </div>
      </Section>

      {providers.length === 0 ? (
        <Section title="Provider 列表">
          <Empty>还没有 Provider。粘贴一个订阅链接开始。</Empty>
        </Section>
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
          {providers.map((provider) => (
            <ProviderCard
              key={provider.id}
              provider={provider}
              busy={busy === provider.id}
              onAct={act}
            />
          ))}
        </div>
      )}
    </div>
  )
}

function ProviderCard({
  provider,
  busy,
  onAct,
}: {
  provider: ProviderView
  busy: boolean
  onAct: (id: string, action: () => Promise<unknown>, ok: string) => Promise<void>
}) {
  const showToast = useUIStore((state) => state.showToast)

  return (
    <div
      style={{
        display: 'flex',
        flexDirection: 'column',
        gap: 7,
        padding: '8px 10px',
        border: '1px solid var(--border)',
        borderRadius: 6,
        background: 'var(--surface)',
      }}
    >
      <div style={{ display: 'flex', alignItems: 'center', gap: 7, flexWrap: 'wrap' }}>
        <span style={{ fontSize: 12.5, fontWeight: 600 }}>{provider.name}</span>
        <Pill>{provider.kind === 'subscription' ? '订阅' : provider.kind === 'file' ? '本地文件' : '节点链接'}</Pill>
        <span className="tnum" style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
          {provider.nodeCount} 节点 · 每 {provider.updateHours}h 更新
        </span>
        {provider.usage.expireAt > 0 ? (
          <Pill colour={provider.usage.expireAt - Date.now() < 3 * 86_400_000 ? 'var(--warn)' : undefined}>
            到期 {formatExpiry(provider.usage.expireAt)}
          </Pill>
        ) : null}
        {!provider.enabled ? <Pill colour="var(--text-faint)">已停用</Pill> : null}
        <span style={{ flex: '1 1 auto' }} />
        <label style={{ display: 'inline-flex', alignItems: 'center', gap: 5, fontSize: 11, cursor: 'pointer' }}>
          <input
            type="checkbox"
            checked={provider.enabled}
            disabled={busy}
            onChange={(event) =>
              void onAct(
                provider.id,
                () => api.patchProvider(provider.id, { enabled: event.target.checked }),
                event.target.checked ? '已启用' : '已停用',
              )
            }
          />
          启用
        </label>
        <Button
          small
          disabled={busy}
          onClick={() => void onAct(provider.id, () => api.refreshProvider(provider.id), '已刷新')}
        >
          刷新
        </Button>
        {provider.hasImportedRouting ? (
          <Button
            small
            disabled={busy}
            title="用这个订阅自带的规则替换当前路由"
            onClick={() =>
              void onAct(provider.id, () => api.useImportedRouting(provider.id), '已套用订阅自带路由')
            }
          >
            使用自带路由
          </Button>
        ) : null}
        <Button
          small
          variant="danger"
          disabled={busy}
          onClick={() => {
            // Deleting a provider removes its nodes from every group that used them,
            // which is not a thing to do by accident.
            if (!window.confirm(`删除 Provider「${provider.name}」及其节点？`)) return
            void onAct(provider.id, () => api.deleteProvider(provider.id), '已删除')
          }}
        >
          删除
        </Button>
      </div>

      <QuotaBar used={provider.usage.used} total={provider.usage.total} />

      {provider.url ? (
        <span
          className="mono selectable"
          style={{
            fontSize: 10.5,
            color: 'var(--text-faint)',
            overflow: 'hidden',
            textOverflow: 'ellipsis',
            whiteSpace: 'nowrap',
          }}
          title={provider.url}
        >
          {provider.url}
        </span>
      ) : null}

      {provider.lastError ? (
        <button
          type="button"
          onClick={() => showToast('error', provider.lastError ?? '')}
          style={{
            textAlign: 'left',
            padding: 0,
            border: 'none',
            background: 'transparent',
            fontSize: 10.5,
            color: 'var(--danger)',
            cursor: 'pointer',
          }}
          className="selectable"
        >
          上次拉取失败：{provider.lastError}
        </button>
      ) : null}
    </div>
  )
}
