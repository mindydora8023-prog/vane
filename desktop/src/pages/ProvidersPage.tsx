/**
 * Providers: subscription URLs, inline node lists, and local YAML/TXT imports.
 *
 * The add form moves into a dedicated Modal so existing providers take center stage,
 * and deletion uses a themed ConfirmDialog instead of window.confirm().
 */

import { useEffect, useMemo, useRef, useState } from 'react'
import {
  ClipboardPaste,
  Copy,
  FileUp,
  Layers,
  MoreHorizontal,
  Pencil,
  Plus,
  RefreshCw,
  Route,
  Trash2,
} from 'lucide-react'
import type { ProviderPatch, ProviderView } from '../api/types'
import { api } from '../api/client'
import { useSnapshotStore, useUIStore } from '../store/stores'
import {
  Button,
  ConfirmDialog,
  Dropzone,
  EmptyState,
  Field,
  Modal,
  Pill,
  Select,
  Switch,
  formatExpiry,
  quotaPercent,
} from '../components/primitives'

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
  return NODE_SCHEMES.some((scheme) => only.startsWith(scheme) && scheme !== 'http://' && scheme !== 'https://')
}

const AUTO_UPDATE_PRESETS = [6, 12, 24, 72] as const

/** Show only the host portion of a subscription URL so paths and tokens stay hidden on screen. */
function formatMaskedHost(rawUrl: string): string {
  try {
    const parsed = new URL(rawUrl)
    if (parsed.host) return parsed.host
  } catch {
    // Fallback for non-standard URLs.
  }
  return rawUrl.replace(/^[a-z]+:\/\//i, '').replace(/[/?#].*$/, '') || rawUrl
}

/** Format used/total/remaining quota bytes in a unified unit with consistent decimal precision. */
function formatQuotaTriple(used: number, total: number): { usedText: string; totalText: string; remText: string } {
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let unit = 0
  let scale = 1
  while (total / scale >= 1024 && unit < units.length - 1) {
    scale *= 1024
    unit += 1
  }
  const suffix = units[unit]!
  const usedVal = Math.max(0, used) / scale
  const totalVal = Math.max(0, total) / scale
  const remVal = Math.max(0, totalVal - usedVal)
  const useDecimal = Math.abs(usedVal - Math.round(usedVal)) >= 0.05 || Math.abs(totalVal - Math.round(totalVal)) >= 0.05
  const fmt = (v: number, forceInt = false) =>
    forceInt && Math.abs(v - Math.round(v)) < 0.05 ? `${Math.round(v)}` : useDecimal ? v.toFixed(1) : `${Math.round(v)}`
  return {
    usedText: `${fmt(usedVal)} ${suffix}`,
    totalText: `${fmt(totalVal, true)} ${suffix}`,
    remText: `${fmt(remVal)} ${suffix}`,
  }
}

function QuotaBar({ used, total }: { used: number; total: number }) {
  if (total <= 0) {
    return (
      <div
        style={{
          fontSize: 11.5,
          color: 'var(--text-faint)',
          minHeight: 28,
          display: 'flex',
          alignItems: 'center',
        }}
      >
        <span className="v-text-cap">该订阅源未提供流量配额信息</span>
      </div>
    )
  }
  const percent = quotaPercent(used, total)
  const barColour =
    percent >= 90 ? 'var(--danger)' : percent >= 75 ? 'var(--warn)' : 'var(--ok)'
  const { usedText, totalText, remText } = formatQuotaTriple(used, total)

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 7 }}>
      <div style={{ height: 5, borderRadius: 999, background: 'var(--surface-raised)', overflow: 'hidden' }}>
        <div style={{ width: `${percent}%`, height: '100%', background: barColour, borderRadius: 999 }} />
      </div>
      <div className="tnum" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', fontSize: 11.5, color: 'var(--text-muted)' }}>
        <span className="v-text-cap">
          已用 {usedText} / {totalText} · {percent}%
        </span>
        <span className="v-text-cap" style={{ color: 'var(--text-faint)' }}>
          剩余 {remText}
        </span>
      </div>
    </div>
  )
}

export function ProvidersPage() {
  const providers = useSnapshotStore((state) => state.snapshot?.providers ?? [])
  const showToast = useUIStore((state) => state.showToast)

  const [addOpen, setAddOpen] = useState(false)
  const [draft, setDraft] = useState('')
  const [name, setName] = useState('')
  const [dialerProxy, setDialerProxy] = useState('')
  const [autoUpdate, setAutoUpdate] = useState(true)
  const [updateHours, setUpdateHours] = useState(24)
  const [adding, setAdding] = useState(false)
  const [refreshingAll, setRefreshingAll] = useState(false)
  const [busy, setBusy] = useState<string | null>(null)
  const [editingProvider, setEditingProvider] = useState<ProviderView | null>(null)
  const [confirmDelete, setConfirmDelete] = useState<ProviderView | null>(null)
  const [confirmImported, setConfirmImported] = useState<ProviderView | null>(null)
  const routes = useSnapshotStore((state) => state.snapshot?.routes ?? [])

  const fileInput = useRef<HTMLInputElement>(null)

  const kind = useMemo(() => (looksLikeNodes(draft) ? 'inline' : 'subscription'), [draft])
  const lineCount = useMemo(
    () => draft.split(/\r?\n/).filter((line) => line.trim()).length,
    [draft],
  )
  const totalNodes = useMemo(
    () => providers.filter((p) => p.enabled).reduce((sum, p) => sum + p.nodeCount, 0),
    [providers],
  )
  const enabledCount = useMemo(() => providers.filter((p) => p.enabled).length, [providers])
  const proxyRoutes = useMemo(() => routes.filter((r) => r.action === 'proxy'), [routes])

  const pasteClipboard = async () => {
    try {
      const text = await navigator.clipboard.readText()
      if (text) setDraft(text)
      else showToast('error', '剪贴板为空')
    } catch {
      showToast('error', '无法读取剪贴板，请手动按 Ctrl+V 粘贴')
    }
  }

  const add = async () => {
    const text = draft.trim()
    if (!text) return
    setAdding(true)
    try {
      const label = name.trim() || (kind === 'subscription' ? '新订阅' : `节点组 ${providers.length + 1}`)
      if (kind === 'subscription') {
        await api.addProvider({
          name: label,
          kind: 'subscription',
          url: text,
          enabled: true,
          updateHours: autoUpdate ? updateHours : 0,
          ...(dialerProxy ? { dialerProxy } : {}),
        })
      } else {
        const links = text.split(/\r?\n/).map((line) => line.trim()).filter(Boolean)
        await api.addProvider({
          name: label,
          kind: 'inline',
          links,
          enabled: true,
          ...(dialerProxy ? { dialerProxy } : {}),
        })
      }
      setDraft('')
      setName('')
      setDialerProxy('')
      setAutoUpdate(true)
      setUpdateHours(24)
      setAddOpen(false)
      showToast('ok', '已添加订阅源')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '添加失败')
    } finally {
      setAdding(false)
    }
  }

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
      await api.importProvider({ name: file.name.replace(/\.(ya?ml|txt)$/i, ''), fileName: file.name, content })
      showToast('ok', '已导入本地节点文件')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '导入失败')
    } finally {
      setBusy(null)
    }
  }

  const refreshAll = async () => {
    const enabled = providers.filter((p) => p.enabled)
    if (enabled.length === 0) {
      showToast('error', '没有已启用的订阅源')
      return
    }
    setRefreshingAll(true)
    let failures = 0
    try {
      for (const p of enabled) {
        try {
          await api.refreshProvider(p.id)
        } catch {
          failures += 1
        }
      }
      if (failures === 0) showToast('ok', `已刷新全部 ${enabled.length} 个订阅源`)
      else showToast('error', `${failures} 个订阅源刷新失败`)
    } finally {
      setRefreshingAll(false)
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
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      {/* Top Toolbar */}
      <div
        className="v-surface"
        style={{
          padding: '14px 18px',
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 12,
          flexWrap: 'wrap',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
          <Layers size={17} style={{ color: 'var(--accent)' }} />
          <div style={{ display: 'flex', flexDirection: 'column', gap: 1 }}>
            <h1 style={{ margin: 0, fontSize: 15, fontWeight: 650 }}>订阅源与节点来源</h1>
            <span className="tnum" style={{ fontSize: 11.5, color: 'var(--text-faint)' }}>
              共 {providers.length} 个来源 · 启用节点 {totalNodes} 个
            </span>
          </div>
        </div>

        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
          <Button
            small
            loading={refreshingAll}
            disabled={enabledCount === 0}
            onClick={() => void refreshAll()}
          >
            <RefreshCw size={12} />
            全部刷新
          </Button>
          <Button small loading={busy === 'import'} onClick={() => fileInput.current?.click()}>
            <FileUp size={12} />
            导入本地文件
          </Button>
          <Button small variant="primary" onClick={() => setAddOpen(true)}>
            <Plus size={13} />
            添加订阅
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
        </div>
      </div>

      {/* Providers Grid */}
      {providers.length === 0 ? (
        <div className="v-surface">
          <EmptyState
            icon={<Layers size={20} />}
            title="还没有订阅源"
            description="支持机场订阅链接、每行一条的节点分享链接，或本地 Clash YAML / TXT 节点文件。"
            action={
              <div style={{ display: 'flex', flexDirection: 'column', gap: 10, width: 320, maxWidth: '100%' }}>
                <Button variant="primary" onClick={() => setAddOpen(true)}>
                  <Plus size={13} />
                  添加订阅
                </Button>
                <Dropzone
                  accept=".yaml,.yml,.txt"
                  hint="或拖拽 / 点击导入本地 .yaml / .yml / .txt 节点文件（≤ 1 MB）"
                  busy={busy === 'import'}
                  onFile={(file) => void importLocalFile(file)}
                />
              </div>
            }
          />
        </div>
      ) : (
        <div
          style={{
            display: 'grid',
            gridTemplateColumns: 'repeat(auto-fill, minmax(min(360px, 100%), 1fr))',
            gap: 14,
          }}
        >
          {providers.map((provider) => (
            <ProviderCard
              key={provider.id}
              provider={provider}
              proxyRoutes={proxyRoutes}
              busy={refreshingAll || busy === provider.id}
              onAct={act}
              onRequestEdit={() => setEditingProvider(provider)}
              onRequestDelete={() => setConfirmDelete(provider)}
              onRequestImported={() => setConfirmImported(provider)}
            />
          ))}
        </div>
      )}

      {/* Add Subscription / Node Links Modal */}
      <Modal
        open={addOpen}
        onClose={() => {
          if (adding) return
          setAddOpen(false)
          setDraft('')
          setName('')
          setDialerProxy('')
          setAutoUpdate(true)
          setUpdateHours(24)
        }}
        title="添加订阅源"
        subtitle="自动识别订阅链接或节点分享链接，无需手动选择类型"
        width={540}
        footer={
          <>
            <Button
              variant="ghost"
              disabled={adding}
              onClick={() => {
                setAddOpen(false)
                setDraft('')
                setName('')
                setDialerProxy('')
                setAutoUpdate(true)
                setUpdateHours(24)
              }}
            >
              取消
            </Button>
            <Button variant="primary" loading={adding} disabled={!draft.trim()} onClick={() => void add()}>
              确认添加
            </Button>
          </>
        }
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
            <Pill colour={draft.trim() ? 'var(--accent)' : undefined}>
              {draft.trim()
                ? kind === 'subscription'
                  ? '识别为：订阅链接'
                  : `识别为：${lineCount} 条节点链接`
                : '等待输入订阅或节点链接'}
            </Pill>
            <Button small onClick={() => void pasteClipboard()}>
              <ClipboardPaste size={12} />
              从剪贴板粘贴
            </Button>
          </div>

          <Field label="订阅链接或节点列表">
            <textarea
              value={draft}
              onChange={(event) => setDraft(event.target.value)}
              placeholder={'https://example.com/api/v1/client/subscribe?token=…\n或粘贴 vmess:// / vless:// / trojan:// / ss:// 等节点链接（每行一条）'}
              rows={5}
              spellCheck={false}
              autoFocus
              className="v-input mono selectable"
              style={{ resize: 'vertical', lineHeight: 1.5 }}
            />
          </Field>

          {proxyRoutes.length > 0 ? (
            <div style={{ display: 'grid', gridTemplateColumns: '1fr 1.15fr', gap: 10 }}>
              <Field label="备注名称（可选）" hint="留空时自动生成">
                <input
                  className="v-input"
                  placeholder="主力机场 / 自建节点"
                  value={name}
                  onChange={(event) => setName(event.target.value)}
                />
              </Field>
              <Field label="前置中转（可选）" hint="作为落地机时经由组拨号">
                <Select
                  value={dialerProxy}
                  onChange={(event) => setDialerProxy(event.target.value)}
                  style={{ width: '100%' }}
                >
                  <option value="">直连出站（无中转）</option>
                  {proxyRoutes.map((route) => (
                    <option key={route.id} value={`group:${route.id}`}>
                      经「{route.name}」组中转
                    </option>
                  ))}
                </Select>
              </Field>
            </div>
          ) : (
            <Field label="备注名称（可选）" hint="留空时会自动生成默认名称">
              <input
                className="v-input"
                placeholder="例如：主力机场 / 自建节点"
                value={name}
                onChange={(event) => setName(event.target.value)}
              />
            </Field>
          )}

          {kind === 'subscription' ? (
            <div
              style={{
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 10,
                padding: '8px 10px',
                borderRadius: 8,
                background: 'color-mix(in srgb, var(--bg) 60%, var(--surface))',
                border: '1px solid var(--border)',
              }}
            >
              <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <Switch
                  checked={autoUpdate}
                  ariaLabel="自动更新订阅"
                  onChange={(next) => setAutoUpdate(next)}
                />
                <span style={{ fontSize: 12.5, fontWeight: 500 }}>自动更新订阅</span>
              </div>
              {autoUpdate ? (
                <Select
                  small
                  aria-label="自动更新间隔"
                  value={updateHours}
                  onChange={(event) => setUpdateHours(Number(event.target.value) || 24)}
                >
                  {AUTO_UPDATE_PRESETS.map((h) => (
                    <option key={h} value={h}>
                      每 {h} 小时
                    </option>
                  ))}
                </Select>
              ) : (
                <span style={{ fontSize: 11.5, color: 'var(--text-faint)' }}>仅手动刷新</span>
              )}
            </div>
          ) : null}

          <div style={{ display: 'flex', flexDirection: 'column', gap: 6, paddingTop: 4, borderTop: '1px solid var(--border)' }}>
            <span style={{ fontSize: 11.5, color: 'var(--text-faint)' }}>或者直接导入本地节点配置</span>
            <Dropzone
              accept=".yaml,.yml,.txt"
              hint="拖拽或点击选择 .yaml / .yml / .txt 节点文件（最大 1 MB）"
              busy={busy === 'import'}
              onFile={(file) => {
                setAddOpen(false)
                void importLocalFile(file)
              }}
            />
          </div>
        </div>
      </Modal>

      {/* Edit Subscription / Inline / File Provider Modal */}
      <EditProviderModal
        provider={editingProvider}
        proxyRoutes={proxyRoutes}
        onClose={() => setEditingProvider(null)}
        onSaved={(message) => {
          setEditingProvider(null)
          showToast('ok', message)
        }}
        onError={(message) => showToast('error', message)}
      />

      {/* Confirm Imported Routing Modal */}
      <ConfirmDialog
        open={Boolean(confirmImported)}
        title="切换为订阅自带路由"
        message={
          confirmImported
            ? `确定使用「${confirmImported.name}」自带的代理组与分流规则吗？启用后将暂停 Vane 内置分流规则。`
            : ''
        }
        confirmLabel="确认套用"
        danger={false}
        busy={Boolean(confirmImported && busy === confirmImported.id)}
        onCancel={() => setConfirmImported(null)}
        onConfirm={() => {
          if (!confirmImported) return
          const target = confirmImported
          setConfirmImported(null)
          // biome-ignore lint/correctness/useHookAtTopLevel: REST API client method, not a React hook
          void act(target.id, () => api.useImportedRouting(target.id), '已套用订阅自带路由')
        }}
      />

      {/* Delete Confirmation Modal */}
      <ConfirmDialog
        open={Boolean(confirmDelete)}
        title="删除订阅源"
        message={
          confirmDelete
            ? `确定删除「${confirmDelete.name}」吗？其包含的 ${confirmDelete.nodeCount} 个节点会从所有路由组中移除。`
            : ''
        }
        confirmLabel="删除"
        busy={Boolean(confirmDelete && busy === confirmDelete.id)}
        onCancel={() => setConfirmDelete(null)}
        onConfirm={() => {
          if (!confirmDelete) return
          const target = confirmDelete
          setConfirmDelete(null)
          void act(target.id, () => api.deleteProvider(target.id), '已删除订阅源')
        }}
      />
    </div>
  )
}

function ProviderCard({
  provider,
  proxyRoutes,
  busy,
  onAct,
  onRequestEdit,
  onRequestDelete,
  onRequestImported,
}: {
  provider: ProviderView
  proxyRoutes: { id: string; name: string }[]
  busy: boolean
  onAct: (id: string, action: () => Promise<unknown>, ok: string) => Promise<void>
  onRequestEdit: () => void
  onRequestDelete: () => void
  onRequestImported: () => void
}) {
  const showToast = useUIStore((state) => state.showToast)
  const menuBtnRef = useRef<HTMLButtonElement>(null)
  const menuRef = useRef<HTMLDivElement>(null)
  const [menuPos, setMenuPos] = useState<{ top: number; left: number } | null>(null)

  useEffect(() => {
    if (!menuPos) return
    const onDown = (event: MouseEvent) => {
      const target = event.target as Node | null
      if (menuRef.current?.contains(target) || menuBtnRef.current?.contains(target)) return
      setMenuPos(null)
    }
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setMenuPos(null)
    }
    const onScroll = () => setMenuPos(null)
    window.addEventListener('mousedown', onDown)
    window.addEventListener('keydown', onKey)
    window.addEventListener('scroll', onScroll, true)
    return () => {
      window.removeEventListener('mousedown', onDown)
      window.removeEventListener('keydown', onKey)
      window.removeEventListener('scroll', onScroll, true)
    }
  }, [menuPos])

  const updateHourOptions = useMemo(() => {
    if (
      provider.updateHours <= 0 ||
      AUTO_UPDATE_PRESETS.includes(provider.updateHours as (typeof AUTO_UPDATE_PRESETS)[number])
    ) {
      return [...AUTO_UPDATE_PRESETS]
    }
    return [...AUTO_UPDATE_PRESETS, provider.updateHours].sort((a, b) => a - b)
  }, [provider.updateHours])

  const copyUrl = async () => {
    if (!provider.url) return
    try {
      await navigator.clipboard.writeText(provider.url)
      showToast('ok', '已复制订阅地址')
    } catch {
      showToast('error', '复制失败')
    }
  }

  const toggleMenu = () => {
    if (menuPos) {
      setMenuPos(null)
      return
    }
    const rect = menuBtnRef.current?.getBoundingClientRect()
    if (!rect) return
    const left = Math.min(window.innerWidth - 176, Math.max(10, rect.right - 168))
    const top = rect.bottom + 6 + 170 > window.innerHeight ? Math.max(10, rect.top - 166) : rect.bottom + 6
    setMenuPos({ top, left })
  }

  return (
    <div
      className="v-surface"
      style={{
        display: 'flex',
        flexDirection: 'column',
        gap: 14,
        padding: '16px 18px',
        opacity: provider.enabled ? 1 : 0.68,
      }}
    >
      {/* Header: Name + Kind + Primary Enable Switch */}
      <div style={{ display: 'flex', alignItems: 'flex-start', justifyContent: 'space-between', gap: 12 }}>
        <div style={{ display: 'flex', flexDirection: 'column', gap: 5, minWidth: 0, flex: 1 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 7, minWidth: 0 }}>
            <span
              title={provider.name}
              className="v-text-cap-ellipsis"
              style={{
                fontSize: 14,
                fontWeight: 650,
                lineHeight: 1.2,
                maxWidth: 220,
              }}
            >
              {provider.name}
            </span>
            <Pill>{provider.kind === 'subscription' ? '订阅链接' : provider.kind === 'file' ? '本地文件' : '节点列表'}</Pill>
            {!provider.enabled ? <Pill colour="var(--text-faint)">已停用</Pill> : null}
          </div>

          <div
            className="tnum"
            style={{
              display: 'flex',
              alignItems: 'center',
              gap: 6,
              fontSize: 11.5,
              color: 'var(--text-faint)',
              minWidth: 0,
            }}
          >
            <span className="v-text-cap" style={{ flex: 'none' }}>
              {provider.nodeCount} 个节点
            </span>
            {provider.usage.expireAt > 0 ? (
              <span
                className="v-text-cap"
                style={{
                  flex: 'none',
                  color: provider.usage.expireAt - Date.now() < 3 * 86_400_000 ? 'var(--warn)' : 'var(--text-faint)',
                }}
              >
                · 到期 {formatExpiry(provider.usage.expireAt)}
              </span>
            ) : null}
            {provider.url ? (
              <>
                <span style={{ flex: 'none' }}>·</span>
                <button
                  type="button"
                  onClick={() => void copyUrl()}
                  title="点击复制完整订阅链接（界面隐藏路径与 Token）"
                  style={{
                    border: 'none',
                    background: 'transparent',
                    padding: 0,
                    cursor: 'pointer',
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: 4,
                    minWidth: 0,
                    color: 'var(--text-faint)',
                  }}
                >
                  <span className="mono v-text-cap-ellipsis" style={{ fontSize: 11, lineHeight: 1.2 }}>
                    {formatMaskedHost(provider.url)}
                  </span>
                  <Copy size={11} style={{ flex: 'none', opacity: 0.75 }} />
                </button>
              </>
            ) : null}
          </div>
        </div>

        <Switch
          tone="ok"
          checked={provider.enabled}
          disabled={busy}
          ariaLabel={`启用 ${provider.name}`}
          onChange={(next) =>
            void onAct(
              provider.id,
              () => api.patchProvider(provider.id, { enabled: next }),
              next ? '已启用订阅源' : '已停用订阅源',
            )
          }
        />
      </div>

      {/* Quota Progress */}
      <QuotaBar used={provider.usage.used} total={provider.usage.total} />

      {/* Last Fetch Error */}
      {provider.lastError ? (
        <div
          className="selectable"
          style={{
            padding: '6px 9px',
            borderRadius: 6,
            background: 'var(--danger-soft)',
            border: '1px solid color-mix(in srgb, var(--danger) 28%, transparent)',
            fontSize: 11.5,
            color: 'var(--danger)',
            lineHeight: 1.45,
          }}
        >
          上次拉取失败：{provider.lastError}
        </div>
      ) : null}

      {/* Single-Line Footer: 28px Uniform Controls + Overflow Menu */}
      <div
        style={{
          marginTop: 'auto',
          paddingTop: 12,
          borderTop: '1px solid var(--border)',
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 8,
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: 6, minWidth: 0 }}>
          <Button
            small
            loading={busy}
            onClick={() => void onAct(provider.id, () => api.refreshProvider(provider.id), '已刷新订阅源')}
          >
            <RefreshCw size={12} />
            刷新
          </Button>

          {provider.kind === 'subscription' ? (
            <Select
              small
              disabled={busy}
              aria-label={`${provider.name} 自动更新周期`}
              value={provider.updateHours}
              onChange={(event) => {
                const nextHours = Number(event.target.value) || 0
                void onAct(
                  provider.id,
                  () => api.patchProvider(provider.id, { updateHours: nextHours }),
                  nextHours > 0 ? `已设为每 ${nextHours} 小时自动更新` : '已关闭自动更新',
                )
              }}
            >
              <option value={0}>手动更新</option>
              {updateHourOptions.map((h) => (
                <option key={h} value={h}>
                  每 {h}h 更新
                </option>
              ))}
            </Select>
          ) : null}

          {proxyRoutes.length > 0 ? (
            <Select
              small
              disabled={busy}
              title="设置链式代理（前置中转路由组），用于机场中转落地"
              value={provider.dialerProxy ?? ''}
              onChange={(event) => {
                const next = event.target.value
                void onAct(
                  provider.id,
                  () => api.patchProvider(provider.id, { dialerProxy: next }),
                  next ? '已更新前置中转设置' : '已取消链式代理',
                )
              }}
              style={{ maxWidth: 138 }}
            >
              <option value="">出站：直连</option>
              {proxyRoutes.map((route) => (
                <option key={route.id} value={`group:${route.id}`}>
                  中转：{route.name}
                </option>
              ))}
            </Select>
          ) : null}
        </div>

        <button
          ref={menuBtnRef}
          type="button"
          title="更多操作"
          aria-haspopup="menu"
          aria-expanded={Boolean(menuPos)}
          disabled={busy}
          onClick={toggleMenu}
          className="v-btn v-btn-ghost v-btn-sm v-btn-icon"
          style={{ width: 28, height: 28, flex: 'none' }}
        >
          <MoreHorizontal size={14} />
        </button>
      </div>

      {menuPos ? (
        <div
          ref={menuRef}
          role="menu"
          className="v-popover-menu"
          style={{ top: menuPos.top, left: menuPos.left, minWidth: 164 }}
        >
          <button
            type="button"
            role="menuitem"
            className="v-context-item"
            onClick={() => {
              setMenuPos(null)
              onRequestEdit()
            }}
          >
            <Pencil size={13} />
            编辑订阅源
          </button>
          {provider.url ? (
            <button
              type="button"
              role="menuitem"
              className="v-context-item"
              onClick={() => {
                setMenuPos(null)
                void copyUrl()
              }}
            >
              <Copy size={13} />
              复制订阅链接
            </button>
          ) : null}
          {provider.hasImportedRouting ? (
            <button
              type="button"
              role="menuitem"
              className="v-context-item"
              onClick={() => {
                setMenuPos(null)
                onRequestImported()
              }}
            >
              <Route size={13} />
              使用自带路由
            </button>
          ) : null}
          <div style={{ height: 1, background: 'var(--border)', margin: '4px 6px' }} />
          <button
            type="button"
            role="menuitem"
            className="v-context-item"
            style={{ color: 'var(--danger)' }}
            onClick={() => {
              setMenuPos(null)
              onRequestDelete()
            }}
          >
            <Trash2 size={13} />
            删除订阅源
          </button>
        </div>
      ) : null}
    </div>
  )
}

function EditProviderModal({
  provider,
  proxyRoutes,
  onClose,
  onSaved,
  onError,
}: {
  provider: ProviderView | null
  proxyRoutes: { id: string; name: string }[]
  onClose: () => void
  onSaved: (message: string) => void
  onError: (message: string) => void
}) {
  const [name, setName] = useState('')
  const [url, setUrl] = useState('')
  const [linksText, setLinksText] = useState('')
  const [dialerProxy, setDialerProxy] = useState('')
  const [autoUpdate, setAutoUpdate] = useState(true)
  const [updateHours, setUpdateHours] = useState(24)
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    if (!provider) return
    setName(provider.name)
    setUrl(provider.url ?? '')
    setLinksText((provider.links ?? []).join('\n'))
    setDialerProxy(provider.dialerProxy ?? '')
    setAutoUpdate(provider.updateHours > 0)
    setUpdateHours(provider.updateHours > 0 ? provider.updateHours : 24)
    setSaving(false)
  }, [provider])

  const isSubscription = provider?.kind === 'subscription'
  const isInline = provider?.kind === 'inline'

  const parsedLinks = useMemo(
    () =>
      linksText
        .split(/\r?\n/)
        .map((line) => line.trim())
        .filter(Boolean),
    [linksText],
  )

  const updateHourOptions = useMemo(() => {
    if (
      updateHours <= 0 ||
      AUTO_UPDATE_PRESETS.includes(updateHours as (typeof AUTO_UPDATE_PRESETS)[number])
    ) {
      return [...AUTO_UPDATE_PRESETS]
    }
    return [...AUTO_UPDATE_PRESETS, updateHours].sort((a, b) => a - b)
  }, [updateHours])

  const urlChanged = Boolean(isSubscription && provider && url.trim() !== (provider.url ?? ''))
  const valid = Boolean(
    provider &&
      name.trim() &&
      (!isSubscription || url.trim()) &&
      (!isInline || parsedLinks.length > 0),
  )

  const dirty = useMemo(() => {
    if (!provider) return false
    if (name.trim() !== provider.name) return true
    if (dialerProxy !== (provider.dialerProxy ?? '')) return true
    if (isSubscription) {
      if (url.trim() !== (provider.url ?? '')) return true
      const nextHours = autoUpdate ? updateHours : 0
      if (nextHours !== provider.updateHours) return true
    }
    if (isInline) {
      const prev = (provider.links ?? []).join('\n')
      if (parsedLinks.join('\n') !== prev) return true
    }
    return false
  }, [provider, name, dialerProxy, isSubscription, isInline, url, autoUpdate, updateHours, parsedLinks])

  const pasteInto = async (target: 'url' | 'links') => {
    try {
      const text = await navigator.clipboard.readText()
      if (!text.trim()) {
        onError('剪贴板为空')
        return
      }
      if (target === 'url') setUrl(text.trim())
      else setLinksText(text.trim())
    } catch {
      onError('无法读取剪贴板，请手动按 Ctrl+V 粘贴')
    }
  }

  const save = async () => {
    if (!provider || !valid || !dirty) return
    setSaving(true)
    try {
      const patch: ProviderPatch = {
        name: name.trim(),
        dialerProxy,
      }
      if (isSubscription) {
        patch.url = url.trim()
        patch.updateHours = autoUpdate ? updateHours : 0
      } else if (isInline) {
        patch.links = parsedLinks
      }
      await api.patchProvider(provider.id, patch)
      onSaved(urlChanged ? '已更新订阅源并重新拉取节点' : '已保存订阅源设置')
    } catch (error) {
      onError(error instanceof Error ? error.message : '保存失败')
    } finally {
      setSaving(false)
    }
  }

  return (
    <Modal
      open={Boolean(provider)}
      onClose={() => {
        if (!saving) onClose()
      }}
      title="编辑订阅源"
      subtitle={
        isSubscription
          ? '修改名称、订阅链接、自动更新或前置中转设置'
          : isInline
            ? '修改名称、节点分享链接或前置中转设置'
            : '修改本地节点源的名称或前置中转设置'
      }
      width={540}
      footer={
        <>
          <Button variant="ghost" disabled={saving} onClick={onClose}>
            取消
          </Button>
          <Button
            variant="primary"
            loading={saving}
            disabled={!valid || !dirty}
            onClick={() => void save()}
          >
            {urlChanged ? '保存并拉取' : '保存更改'}
          </Button>
        </>
      }
    >
      {provider ? (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          {proxyRoutes.length > 0 ? (
            <div style={{ display: 'grid', gridTemplateColumns: '1fr 1.15fr', gap: 10 }}>
              <Field label="备注名称">
                <input
                  className="v-input"
                  placeholder="主力机场 / 自建节点"
                  value={name}
                  autoFocus
                  onChange={(event) => setName(event.target.value)}
                />
              </Field>
              <Field label="前置中转" hint="作为落地机时经由组拨号">
                <Select
                  value={dialerProxy}
                  onChange={(event) => setDialerProxy(event.target.value)}
                  style={{ width: '100%' }}
                >
                  <option value="">直连出站（无中转）</option>
                  {proxyRoutes.map((route) => (
                    <option key={route.id} value={`group:${route.id}`}>
                      经「{route.name}」组中转
                    </option>
                  ))}
                </Select>
              </Field>
            </div>
          ) : (
            <Field label="备注名称">
              <input
                className="v-input"
                placeholder="例如：主力机场 / 自建节点"
                value={name}
                autoFocus
                onChange={(event) => setName(event.target.value)}
              />
            </Field>
          )}

          {isSubscription ? (
            <>
              <div style={{ display: 'flex', flexDirection: 'column', gap: 5 }}>
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
                  <span style={{ fontSize: 12, fontWeight: 500, color: 'var(--text-muted)' }}>订阅链接</span>
                  <Button small variant="ghost" onClick={() => void pasteInto('url')}>
                    <ClipboardPaste size={12} />
                    粘贴
                  </Button>
                </div>
                <input
                  className="v-input mono selectable"
                  placeholder="https://example.com/api/v1/client/subscribe?token=…"
                  spellCheck={false}
                  value={url}
                  onChange={(event) => setUrl(event.target.value)}
                />
                {urlChanged ? (
                  <span style={{ fontSize: 11.5, color: 'var(--accent)' }}>
                    修改链接后保存将自动重新拉取节点，拉取失败会保留原订阅不变
                  </span>
                ) : null}
              </div>

              <div
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                  gap: 10,
                  padding: '8px 10px',
                  borderRadius: 8,
                  background: 'color-mix(in srgb, var(--bg) 60%, var(--surface))',
                  border: '1px solid var(--border)',
                }}
              >
                <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                  <Switch
                    checked={autoUpdate}
                    ariaLabel="自动更新订阅"
                    onChange={(next) => setAutoUpdate(next)}
                  />
                  <span style={{ fontSize: 12.5, fontWeight: 500 }}>自动更新订阅</span>
                </div>
                {autoUpdate ? (
                  <Select
                    small
                    aria-label="自动更新间隔"
                    value={updateHours}
                    onChange={(event) => setUpdateHours(Number(event.target.value) || 24)}
                  >
                    {updateHourOptions.map((h) => (
                      <option key={h} value={h}>
                        每 {h} 小时
                      </option>
                    ))}
                  </Select>
                ) : (
                  <span style={{ fontSize: 11.5, color: 'var(--text-faint)' }}>仅手动刷新</span>
                )}
              </div>
            </>
          ) : null}

          {isInline ? (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
                <Pill colour={parsedLinks.length > 0 ? 'var(--accent)' : undefined}>
                  {parsedLinks.length > 0 ? `共 ${parsedLinks.length} 条节点链接` : '请至少保留一条节点链接'}
                </Pill>
                <Button small variant="ghost" onClick={() => void pasteInto('links')}>
                  <ClipboardPaste size={12} />
                  粘贴
                </Button>
              </div>
              <textarea
                value={linksText}
                onChange={(event) => setLinksText(event.target.value)}
                placeholder={'vmess:// / vless:// / trojan:// / ss://（每行一条）'}
                rows={6}
                spellCheck={false}
                className="v-input mono selectable"
                style={{ resize: 'vertical', lineHeight: 1.5 }}
              />
            </div>
          ) : null}
        </div>
      ) : null}
    </Modal>
  )
}
