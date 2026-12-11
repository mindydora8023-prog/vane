/**
 * Routes: priority ordering, embedded node selection/testing, pool filtering,
 * custom domain rules, per-app rules, and external rule sets.
 *
 * The right pane is split into focused sub-tabs so users never have to scroll
 * through 400 lines of unrelated forms to reach rules or node picks.
 */

import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  ArrowDown,
  ArrowUp,
  Check,
  Compass,
  ExternalLink,
  Filter,
  ListChecks,
  Lock,
  Plus,
  RefreshCw,
  Sliders,
  Trash2,
  Unlock,
  Waypoints,
} from 'lucide-react'
import {
  type Action,
  type AppRule,
  type DNSQueryResult,
  type Policy,
  type RouteFilterPreview,
  type RouteView,
  type RuleTestResult,
} from '../api/types'
import { api } from '../api/client'
import { useSnapshotStore, useTickStore, useUIStore } from '../store/stores'
import { RegionFlag, cleanNodeDisplayName, resolveCountryCode } from '../components/RegionFlag'
import {
  Button,
  Checkbox,
  ConfirmDialog,
  DelayBadge,
  Empty,
  MiddleTruncate,
  Pill,
  SearchInput,
  Section,
  SegmentedControl,
  Select,
  Switch,
} from '../components/primitives'

type RouteSubTab = 'rules' | 'pool' | 'apps'

const ACTION_LABEL: Record<Action, string> = {
  proxy: '代理',
  direct: '直连',
  reject: '拒绝',
}

const ACTION_COLOUR: Record<Action, string> = {
  proxy: 'var(--accent)',
  direct: 'var(--text-muted)',
  reject: 'var(--danger)',
}

const POLICY_LABEL: Record<Policy, string> = {
  auto: '自动',
  fallback: '故障转移',
  fixed: '固定',
}

const POLICIES: { value: Policy; label: string }[] = [
  { value: 'auto', label: '自动' },
  { value: 'fallback', label: '故障转移' },
  { value: 'fixed', label: '固定' },
]

const RULE_PREFIXES = ['DOMAIN-SUFFIX,', 'DOMAIN,', 'DOMAIN-KEYWORD,', 'IP-CIDR,']

/** Concise, non-contradictory rule/service summary for the left priority list. */
function formatRouteCount(route: RouteView): string {
  if (route.rules.length > 0 && route.services.length > 0) {
    return `${route.rules.length} 规则 · ${route.services.length} 集合`
  }
  if (route.rules.length > 0) return `${route.rules.length} 规则`
  if (route.services.length > 0) return `内置 ${route.services.length} 集合`
  if (route.ruleSets.length > 0) return `${route.ruleSets.length} 规则集`
  return route.id === 'default' ? '兜底' : '0 规则'
}

/** Leaf tick subscriber: clickable right-aligned current exit button in the route header. */
function RouteHeaderExitButton({
  route,
  onOpenProxies,
}: {
  route: RouteView
  onOpenProxies: () => void
}) {
  const live = useTickStore((state) => state.routeNodes[route.id])
  const nodeName = live?.node || route.currentNode
  const delay = live?.delay ?? route.currentDelay
  const matched = route.nodes.find((n) => n.name === nodeName)
  const flagCode = resolveCountryCode({ name: nodeName, exitCountry: matched?.exitCountry })

  return (
    <button
      type="button"
      onClick={onOpenProxies}
      title={nodeName ? `当前出口：${nodeName}（点击前往节点页切换）` : '前往节点页选择节点'}
      className="v-btn v-btn-default v-btn-sm"
      style={{ padding: '0 10px', gap: 10, maxWidth: 340 }}
    >
      {nodeName ? (
        <>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 7, minWidth: 0 }}>
            <RegionFlag code={flagCode} size={17} />
            <span
              className="v-text-cap-ellipsis"
              style={{
                fontSize: 12,
                fontWeight: 550,
                lineHeight: 1.2,
                color: 'var(--text)',
                maxWidth: 190,
              }}
            >
              {cleanNodeDisplayName(nodeName)}
            </span>
          </span>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 8, flex: 'none' }}>
            <DelayBadge delay={delay} />
            <ExternalLink size={12} style={{ color: 'var(--text-faint)', flex: 'none', display: 'block' }} />
          </span>
        </>
      ) : (
        <>
          <span className="v-text-cap" style={{ fontSize: 12, lineHeight: 1.2 }}>
            去节点页选节点
          </span>
          <ExternalLink size={12} style={{ color: 'var(--text-faint)', flex: 'none', display: 'block' }} />
        </>
      )}
    </button>
  )
}

export function RoutesPage({
  embedded,
}: {
  embedded?: { routeId: string; subTab: 'rules' | 'pool' | 'apps' }
} = {}) {
  const routes = useSnapshotStore((state) => state.snapshot?.routes ?? [])
  const lockWarning = useSnapshotStore((state) => state.snapshot?.lockWarning ?? '')
  const openRouteDrawer = useUIStore((state) => state.openRouteDrawer)
  const setFocusRouteId = useUIStore((state) => state.setFocusRouteId)
  const selectedRouteId = useUIStore((state) => state.selectedRouteId)
  const setSelectedRouteId = useUIStore((state) => state.setSelectedRouteId)
  const showToast = useUIStore((state) => state.showToast)

  const [selectedId, setSelectedId] = useState<string | null>(() => selectedRouteId)
  const ruleInputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (selectedRouteId) {
      setSelectedId(selectedRouteId)
      setSelectedRouteId(null)
    }
  }, [selectedRouteId, setSelectedRouteId])
  const [subTab, setSubTab] = useState<RouteSubTab>('rules')
  const [host, setHost] = useState('')
  const [result, setResult] = useState<RuleTestResult | null>(null)
  const [testing, setTesting] = useState(false)
  const [dnsResult, setDnsResult] = useState<DNSQueryResult | null>(null)
  const [dnsLoading, setDnsLoading] = useState(false)

  const [ruleSearch, setRuleSearch] = useState('')
  const [ruleDraft, setRuleDraft] = useState('')
  const [ruleDropDraft, setRuleDropDraft] = useState(false)
  const [setName, setSetName] = useState('')
  const [setUrl, setSetUrl] = useState('')
  const [confirmDelSet, setConfirmDelSet] = useState<{ id: string; name: string } | null>(null)
  const [busy, setBusy] = useState<string | null>(null)
  const [dragIdx, setDragIdx] = useState<number | null>(null)
  const [dropPos, setDropPos] = useState<{ index: number; after: boolean } | null>(null)
  const [servicesExpanded, setServicesExpanded] = useState(false)
  const [servicesEditing, setServicesEditing] = useState(false)

  const [appRules, setAppRules] = useState<AppRule[]>([])
  const [appProcess, setAppProcess] = useState('')
  const [appGroup, setAppGroup] = useState('')

  const reloadAppRules = useCallback(async () => {
    try {
      setAppRules(await api.appRules())
    } catch {
      // Keep prior list on transient failure.
    }
  }, [])

  useEffect(() => {
    void reloadAppRules()
  }, [reloadAppRules])

  const selected = useMemo(() => {
    if (routes.length === 0) return null
    const targetId = embedded?.routeId ?? selectedId
    return routes.find((route) => route.id === targetId) ?? routes[0] ?? null
  }, [routes, selectedId, embedded?.routeId])

  useEffect(() => {
    setServicesExpanded(false)
  }, [selected?.id])

  const padX = embedded ? 24 : 18
  const activeSubTab: RouteSubTab = embedded?.subTab ?? subTab
  // Ensure non-proxy routes never stay stuck on a proxy-only sub-tab.
  const effectiveSubTab: RouteSubTab =
    selected && selected.action !== 'proxy' && activeSubTab === 'pool'
      ? 'rules'
      : activeSubTab

  const reorder = async (from: number, to: number) => {
    if (to < 0 || to >= routes.length) return
    const ids = routes.map((route) => route.id)
    const [moved] = ids.splice(from, 1)
    if (!moved) return
    ids.splice(to, 0, moved)
    setBusy('reorder')
    try {
      await api.reorder(ids)
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '调整顺序失败')
    } finally {
      setBusy(null)
    }
  }

  const test = async () => {
    const address = host.trim()
    if (!address) return
    setTesting(true)
    try {
      setResult(await api.testAddress(address))
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '测试失败')
      setResult(null)
    } finally {
      setTesting(false)
    }
  }

  const queryDns = async () => {
    const raw = host.trim().replace(/^https?:\/\//i, '').split('/')[0]?.split(':')[0] ?? ''
    if (!raw) return
    setDnsLoading(true)
    try {
      setDnsResult(await api.queryDns(raw, 'A'))
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : 'DNS 查询失败')
    } finally {
      setDnsLoading(false)
    }
  }

  const act = async (key: string, action: () => Promise<unknown>, ok?: string) => {
    setBusy(key)
    try {
      await action()
      if (ok) showToast('ok', ok)
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '操作失败')
    } finally {
      setBusy(null)
    }
  }

  const setPolicy = async (route: RouteView, policy: Policy) => {
    setBusy(`policy:${route.id}`)
    try {
      await api.setPolicy(route.id, policy)
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '修改策略失败')
    } finally {
      setBusy(null)
    }
  }

  const setLock = async (route: RouteView, locked: boolean) => {
    setBusy(`lock:${route.id}`)
    try {
      const response = await api.setLock(route.id, locked)
      if (response.warning) showToast('error', response.warning)
      else showToast('ok', locked ? '已锁定出口' : '已解除出口锁定')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '修改锁定失败')
    } finally {
      setBusy(null)
    }
  }

  const setRejectDrop = async (route: RouteView, rejectDrop: boolean) => {
    setBusy(`rejectdrop:${route.id}`)
    try {
      await api.setRejectDrop(route.id, rejectDrop)
      showToast('ok', rejectDrop ? '已开启整组静音丢弃（REJECT-DROP）' : '已切回普通拦截（REJECT）')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '切换失败')
    } finally {
      setBusy(null)
    }
  }

  const serviceCatalog = useSnapshotStore((s) => s.snapshot?.serviceCatalog ?? [])

  useEffect(() => {
    setServicesEditing(false)
  }, [selected?.id])

  const serviceOwnerMap = useMemo(() => {
    const owners = new Map<string, string>()
    for (const r of routes) {
      if (r.id === selected?.id) continue
      for (const s of r.services) {
        if (!owners.has(s.id)) owners.set(s.id, r.name)
      }
    }
    return owners
  }, [routes, selected?.id])

  const toggleRouteService = async (route: RouteView, serviceId: string) => {
    const current = new Set(route.services.map((s) => s.id))
    if (current.has(serviceId)) current.delete(serviceId)
    else current.add(serviceId)
    const ordered = serviceCatalog.map((s) => s.id).filter((id) => current.has(id))
    setBusy(`services:${route.id}`)
    try {
      await api.setRouteServices(route.id, ordered)
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '更新内置服务失败')
    } finally {
      setBusy(null)
    }
  }

  const addAppRule = async () => {
    const process = appProcess.trim()
    if (!process) return
    const groupId = appGroup || selected?.id || routes[0]?.id
    if (!groupId) {
      showToast('error', '还没有路由组')
      return
    }
    setBusy('app:add')
    try {
      await api.addAppRule(groupId, process)
      setAppProcess('')
      await reloadAppRules()
      showToast('ok', `已让 ${process} 走该路由组`)
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '添加失败')
    } finally {
      setBusy(null)
    }
  }

  const removeAppRule = async (rule: AppRule) => {
    setBusy(`app:${rule.process}`)
    try {
      await api.deleteAppRule(rule.process)
      await reloadAppRules()
      showToast('ok', `已删除 ${rule.process} 的规则`, {
        label: '撤销',
        onClick: async () => {
          try {
            await api.addAppRule(rule.groupId, rule.process)
            await reloadAppRules()
            showToast('ok', `已恢复 ${rule.process} 的规则`)
          } catch (error) {
            showToast('error', error instanceof Error ? error.message : '恢复规则失败')
          }
        },
      })
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '删除失败')
    } finally {
      setBusy(null)
    }
  }

  const filteredRules = useMemo(() => {
    if (!selected) return []
    const needle = ruleSearch.trim().toLowerCase()
    if (!needle) return selected.rules
    return selected.rules.filter(
      (r) => r.text.toLowerCase().includes(needle) || r.type.toLowerCase().includes(needle),
    )
  }, [selected, ruleSearch])

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: embedded ? 0 : 16 }}>
      {/* Top Address Rule Tester */}
      {!embedded ? (
      <div
        className="v-surface"
        style={{
          padding: `12px ${padX}px`,
          display: 'flex',
          flexDirection: 'column',
          gap: 8,
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 12.5, fontWeight: 550, color: 'var(--text-muted)' }}>
            <Compass size={14} style={{ color: 'var(--accent)', flex: 'none', display: 'block' }} />
            <span className="v-text-cap" style={{ lineHeight: 1.2 }}>分流诊断</span>
          </span>
          <input
            className="v-input mono"
            style={{ flex: '1 1 260px', maxWidth: 380 }}
            placeholder="输入域名或地址验证命中路由，例如 api.github.com:443"
            value={host}
            spellCheck={false}
            onChange={(event) => setHost(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === 'Enter') void test()
            }}
          />
          <Button variant="primary" loading={testing} disabled={!host.trim()} onClick={() => void test()}>
            测试归属
          </Button>
          <Button variant="default" loading={dnsLoading} disabled={!host.trim()} onClick={() => void queryDns()} title="通过内核解析该域名并检测是否命中 Fake-IP">
            DNS 解析
          </Button>
          {result ? (
            <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap', fontSize: 12 }}>
              <span style={{ color: 'var(--text-faint)' }}>→</span>
              {result.matched ? (
                <>
                  <Pill title={result.matched.source}>{result.matched.rule}</Pill>
                  <span style={{ color: 'var(--text-faint)', fontSize: 11.5 }}>来自 {result.matched.source}</span>
                </>
              ) : (
                <Pill colour="var(--warn)">未命中显式规则</Pill>
              )}
              <Pill colour={ACTION_COLOUR[result.action]}>{ACTION_LABEL[result.action]}</Pill>
              {result.groupName ? (
                <button
                  type="button"
                  onClick={() => {
                    if (result.groupId) setSelectedId(result.groupId)
                  }}
                  title="点击跳转到该路由组"
                  style={{
                    border: 'none',
                    background: 'transparent',
                    padding: 0,
                    fontWeight: 600,
                    color: 'var(--text)',
                    cursor: result.groupId ? 'pointer' : 'default',
                    textDecoration: result.groupId ? 'underline' : 'none',
                    textUnderlineOffset: 3,
                  }}
                >
                  {result.groupName}
                </button>
              ) : null}
              {result.outbound ? (
                <span className="mono selectable" style={{ color: 'var(--text-muted)', fontSize: 11.5 }}>
                  ({result.outbound})
                </span>
              ) : null}
              {selected && selected.id !== 'default' ? (
                <Button
                  small
                  variant="ghost"
                  onClick={() => {
                    const cleanHost = result.host.replace(/^https?:\/\//i, '').split('/')[0]?.split(':')[0] ?? result.host
                    setSubTab('rules')
                    setRuleDraft(`DOMAIN-SUFFIX,${cleanHost}`)
                    window.setTimeout(() => ruleInputRef.current?.focus(), 30)
                  }}
                >
                  <Plus size={12} />
                  加入「{selected.name}」规则
                </Button>
              ) : null}
              {result.note ? <span style={{ color: 'var(--text-faint)', fontSize: 11.5 }}>{result.note}</span> : null}
            </div>
          ) : (
            <span className="v-text-cap" style={{ fontSize: 11.5, lineHeight: 1.2, color: 'var(--text-faint)' }}>
              按当前优先级规则树模拟一次地址路由判断，或查询内核 DNS / Fake-IP
            </span>
          )}
        </div>
        {dnsResult ? (
          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              gap: 8,
              flexWrap: 'wrap',
              paddingTop: 6,
              borderTop: '1px solid var(--border)',
              fontSize: 11.5,
            }}
          >
            <span style={{ color: 'var(--text-muted)', fontWeight: 550 }}>DNS ({dnsResult.type})</span>
            <span className="mono selectable" style={{ color: 'var(--text)' }}>{dnsResult.name}</span>
            {dnsResult.isFakeIp ? <Pill colour="var(--info)">Fake-IP</Pill> : null}
            {dnsResult.answers.length === 0 ? (
              <span style={{ color: 'var(--warn)' }}>无解析记录（status={dnsResult.status}）</span>
            ) : (
              dnsResult.answers.slice(0, 6).map((ans, idx) => (
                <Pill key={`${ans.data}-${idx}`} title={`TTL ${ans.ttl}s`}>
                  <span className="mono selectable">{ans.data}</span>
                </Pill>
              ))
            )}
          </div>
        ) : null}
      </div>

      ) : null}

      {/* Master-Detail Split (single-column inline when embedded inside ProxiesPage) */}
      <div
        style={
          embedded
            ? { display: 'flex', flexDirection: 'column', minWidth: 0 }
            : { display: 'grid', gridTemplateColumns: '256px 1fr', gap: 16, alignItems: 'start' }
        }
      >
        {/* Left: Priority List (supports drag-and-drop reordering) */}
        {!embedded ? (
        <Section
          title="匹配优先级"
          subtitle="拖拽或箭头排序 · 越靠前越优先"
          icon={<Waypoints size={14} />}
          noPadding
        >
          {routes.length === 0 ? (
            <Empty>还没有路由组。</Empty>
          ) : (
            routes.map((route, index) => {
              const active = selected?.id === route.id
              const dropClass =
                dropPos?.index === index ? (dropPos.after ? 'v-drop-after' : 'v-drop-before') : ''
              return (
                <div
                  key={route.id}
                  draggable={busy !== 'reorder'}
                  onDragStart={(event) => {
                    setDragIdx(index)
                    event.dataTransfer.effectAllowed = 'move'
                    event.dataTransfer.setData('text/plain', route.id)
                  }}
                  onDragOver={(event) => {
                    if (dragIdx === null || dragIdx === index) return
                    event.preventDefault()
                    const rect = event.currentTarget.getBoundingClientRect()
                    const after = event.clientY - rect.top > rect.height / 2
                    setDropPos({ index, after })
                  }}
                  onDragLeave={(event) => {
                    if (event.currentTarget.contains(event.relatedTarget as Node | null)) return
                    if (dropPos?.index === index) setDropPos(null)
                  }}
                  onDrop={(event) => {
                    event.preventDefault()
                    if (dragIdx !== null && dropPos) {
                      let to = dropPos.after ? dropPos.index + 1 : dropPos.index
                      if (dragIdx < to) to -= 1
                      if (to !== dragIdx) void reorder(dragIdx, to)
                    }
                    setDragIdx(null)
                    setDropPos(null)
                  }}
                  onDragEnd={() => {
                    setDragIdx(null)
                    setDropPos(null)
                  }}
                  onClick={() => setSelectedId(route.id)}
                  className={`v-row ${dropClass} ${
                    dragIdx !== null ? (dragIdx === index ? 'v-drag-origin' : 'v-drag-dim') : ''
                  }`}
                  style={{
                    display: 'grid',
                    gridTemplateColumns: '18px 1fr auto',
                    gap: 10,
                    alignItems: 'center',
                    padding: '10px 12px',
                    background: active ? 'var(--surface-raised)' : undefined,
                    borderBottom: index === routes.length - 1 ? 'none' : '1px solid var(--border)',
                    boxShadow: active && !dropClass ? `inset 2px 0 0 ${ACTION_COLOUR[route.action]}` : undefined,
                    cursor: 'grab',
                  }}
                >
                  <span className="tnum" style={{ fontSize: 11.5, color: 'var(--text-faint)', textAlign: 'center' }}>
                    {index + 1}
                  </span>
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 3, minWidth: 0 }}>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 6, minWidth: 0 }}>
                      <span
                        style={{
                          width: 6,
                          height: 6,
                          borderRadius: '50%',
                          background: ACTION_COLOUR[route.action],
                          flex: 'none',
                        }}
                      />
                      <span
                        style={{
                          fontSize: 13,
                          fontWeight: active ? 650 : 550,
                          lineHeight: 1.25,
                          color: 'var(--text)',
                          overflow: 'hidden',
                          textOverflow: 'ellipsis',
                          whiteSpace: 'nowrap',
                        }}
                      >
                        {route.name}
                      </span>
                      {route.locked ? (
                        <Lock
                          size={11}
                          style={{ color: route.lockEffective ? 'var(--ok)' : 'var(--warn)', flex: 'none' }}
                        />
                      ) : null}
                    </div>
                    <span
                      className="tnum"
                      style={{
                        fontSize: 11.5,
                        lineHeight: 1.2,
                        color: 'var(--text-faint)',
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                        whiteSpace: 'nowrap',
                      }}
                    >
                      {route.action === 'proxy'
                        ? `${ACTION_LABEL[route.action]} · ${POLICY_LABEL[route.policy]} · ${formatRouteCount(route)}`
                        : `${ACTION_LABEL[route.action]} · ${formatRouteCount(route)}`}
                    </span>
                  </div>
                  <div className="v-row-hover-actions" style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
                    <button
                      type="button"
                      title="上移优先级"
                      disabled={index === 0 || busy === 'reorder'}
                      onClick={(event) => {
                        event.stopPropagation()
                        void reorder(index, index - 1)
                      }}
                      className="v-btn v-btn-ghost v-btn-sm"
                      style={{ width: 22, height: 18, padding: 0 }}
                    >
                      <ArrowUp size={11} />
                    </button>
                    <button
                      type="button"
                      title="下移优先级"
                      disabled={index === routes.length - 1 || busy === 'reorder'}
                      onClick={(event) => {
                        event.stopPropagation()
                        void reorder(index, index + 1)
                      }}
                      className="v-btn v-btn-ghost v-btn-sm"
                      style={{ width: 22, height: 18, padding: 0 }}
                    >
                      <ArrowDown size={11} />
                    </button>
                  </div>
                </div>
              )
            })
          )}
        </Section>

        ) : null}

        {/* Right: Unified Route Group Detail Card */}
        {selected ? (
          <div
            className={embedded ? undefined : 'v-surface'}
            style={{ display: 'flex', flexDirection: 'column', minWidth: 0, overflow: 'hidden' }}
          >
            {/* Top Header Zone (hidden when embedded in ProxiesPage, except REJECT-DROP toggle) */}
            {embedded ? (
              selected.action === 'reject' && effectiveSubTab === 'rules' ? (
                <div
                  style={{
                    padding: `12px ${padX}px`,
                    borderBottom: '1px solid var(--border)',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    gap: 12,
                  }}
                >
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
                    <span style={{ fontSize: 12.5, fontWeight: 550 }}>整组静音丢弃（REJECT-DROP）</span>
                    <span style={{ fontSize: 11.5, color: 'var(--text-faint)' }}>
                      适合拦截 UDP/QUIC 或防疯狂重试；普通网页 TCP 广告保持 REJECT 可避免浏览器等超时。
                    </span>
                  </div>
                  <Switch
                    checked={Boolean(selected.rejectDrop)}
                    disabled={busy === `rejectdrop:${selected.id}`}
                    ariaLabel="整组静音丢弃"
                    onChange={(next) => void setRejectDrop(selected, next)}
                  />
                </div>
              ) : null
            ) : (
            <>
            <div style={{ padding: '16px 18px 14px', display: 'flex', flexDirection: 'column', gap: 12 }}>
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12, flexWrap: 'wrap' }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
                  <h2 style={{ margin: 0, fontSize: 16, fontWeight: 650, lineHeight: 1.2 }}>{selected.name}</h2>
                  <Pill colour={ACTION_COLOUR[selected.action]}>{ACTION_LABEL[selected.action]}</Pill>
                  {selected.builtin ? <Pill>内置分组</Pill> : null}
                </div>

                {selected.action === 'proxy' ? (
                  <RouteHeaderExitButton
                    route={selected}
                    onOpenProxies={() => {
                      setFocusRouteId(selected.id)
                      openRouteDrawer(null)
                    }}
                  />
                ) : null}
              </div>

              {selected.action === 'proxy' ? (
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12, flexWrap: 'wrap' }}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
                    <span className="v-text-cap" style={{ fontSize: 12, lineHeight: 1.2, color: 'var(--text-muted)' }}>
                      选路策略
                    </span>
                    <SegmentedControl
                      small
                      value={selected.policy}
                      options={POLICIES}
                      disabled={busy === `policy:${selected.id}`}
                      onChange={(p) => void setPolicy(selected, p)}
                    />
                  </div>

                  <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                    <span style={{ display: 'inline-flex', alignItems: 'center', gap: 5, fontSize: 12, color: 'var(--text-muted)' }}>
                      {selected.locked ? <Lock size={12} /> : <Unlock size={12} />}
                      锁定出口
                    </span>
                    <Switch
                      checked={selected.locked}
                      disabled={busy === `lock:${selected.id}`}
                      onChange={(next) => void setLock(selected, next)}
                    />
                    {selected.locked ? (
                      selected.lockEffective ? (
                        <Pill colour="var(--ok)">已锁定并生效</Pill>
                      ) : (
                        <Pill colour="var(--warn)" title={selected.lockWarning}>
                          锁定未生效
                        </Pill>
                      )
                    ) : null}
                  </div>
                </div>
              ) : selected.action === 'reject' ? (
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12 }}>
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
                    <span style={{ fontSize: 12.5, fontWeight: 550 }}>整组静音丢弃（REJECT-DROP）</span>
                    <span style={{ fontSize: 11.5, color: 'var(--text-faint)' }}>
                      适合拦截 UDP/QUIC 或防疯狂重试；普通网页 TCP 广告保持 REJECT 可避免浏览器等超时。
                    </span>
                  </div>
                  <Switch
                    checked={Boolean(selected.rejectDrop)}
                    disabled={busy === `rejectdrop:${selected.id}`}
                    ariaLabel="整组静音丢弃"
                    onChange={(next) => void setRejectDrop(selected, next)}
                  />
                </div>
              ) : null}

              {selected.locked && !selected.lockEffective ? (
                <div
                  style={{
                    padding: '8px 12px',
                    borderRadius: 8,
                    background: 'var(--warn-soft)',
                    border: '1px solid color-mix(in srgb, var(--warn) 28%, transparent)',
                    fontSize: 11.5,
                    lineHeight: 1.5,
                    color: 'var(--warn)',
                  }}
                >
                  {selected.lockWarning ||
                    lockWarning ||
                    '系统代理模式下出口锁定无法阻止应用绕过代理直连；改为 TUN 模式后才会全量生效。'}
                </div>
              ) : null}
            </div>

            {/* Underline Sub-Tab Bar (fused directly above content, left-aligned at exact 18px) */}
            <div
              role="tablist"
              style={{
                padding: '0 18px',
                display: 'flex',
                alignItems: 'center',
                gap: 22,
                borderTop: '1px solid var(--border)',
                borderBottom: '1px solid var(--border)',
              }}
            >
              {(selected.action === 'proxy'
                ? ([
                    { value: 'rules' as const, label: `分流规则 (${selected.rules.length})`, icon: <ListChecks size={13} /> },
                    { value: 'pool' as const, label: `节点池筛选 (${selected.matchedNodes})`, icon: <Filter size={13} /> },
                    { value: 'apps' as const, label: '进程与规则集', icon: <Sliders size={13} /> },
                  ])
                : ([
                    { value: 'rules' as const, label: `分流规则 (${selected.rules.length})`, icon: <ListChecks size={13} /> },
                    { value: 'apps' as const, label: '进程与规则集', icon: <Sliders size={13} /> },
                  ])
              ).map((tabItem) => {
                const active = effectiveSubTab === tabItem.value
                return (
                  <button
                    key={tabItem.value}
                    type="button"
                    role="tab"
                    aria-selected={active}
                    onClick={() => setSubTab(tabItem.value)}
                    className={`v-tab-underline ${active ? 'v-tab-underline-active' : ''}`}
                  >
                    {tabItem.icon}
                    <span className="v-text-cap">{tabItem.label}</span>
                  </button>
                )
              })}
            </div>

            </>
            )}

            {/* Sub-Tab 1: Node Pool Selection Editor */}
            {effectiveSubTab === 'pool' && selected.action === 'proxy' ? (
              <NodeSelectionEditor key={selected.id} route={selected} padX={padX} />
            ) : null}

            {/* Sub-Tab 2: Custom Rules + Builtin Services */}
            {effectiveSubTab === 'rules' ? (
              <div style={{ display: 'flex', flexDirection: 'column' }}>
                {selected.id !== 'default' && (serviceCatalog.length > 0 || selected.services.length > 0) ? (
                  <div
                    style={{
                      display: 'flex',
                      flexDirection: 'column',
                      gap: 10,
                      padding: `12px ${padX}px`,
                      borderBottom: '1px solid var(--border)',
                    }}
                  >
                    <div
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        gap: 10,
                        flexWrap: 'wrap',
                      }}
                    >
                      <span className="v-text-cap" style={{ fontSize: 12, lineHeight: 1.2, color: 'var(--text-muted)', minWidth: 56, flex: 'none' }}>内置服务</span>
                      <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap', flex: 1 }}>
                        {!servicesEditing ? (
                          selected.services.length > 0 ? (
                            <>
                              {(servicesExpanded ? selected.services : selected.services.slice(0, 5)).map((service) => (
                                <Pill key={service.id}>{service.name}</Pill>
                              ))}
                              {selected.services.length > 5 ? (
                                <button
                                  type="button"
                                  onClick={() => setServicesExpanded((v) => !v)}
                                  title={
                                    servicesExpanded
                                      ? '收起内置服务集合'
                                      : selected.services
                                          .slice(5)
                                          .map((s) => s.name)
                                          .join(' · ')
                                  }
                                  className="v-btn v-btn-default v-btn-sm"
                                  style={{ height: 22, padding: '0 8px', fontSize: 11, borderRadius: 999 }}
                                >
                                  <span className="v-text-cap">
                                    {servicesExpanded ? '收起' : `+${selected.services.length - 5}`}
                                  </span>
                                </button>
                              ) : null}
                            </>
                          ) : (
                            <span style={{ fontSize: 12, color: 'var(--text-faint)' }}>未绑定</span>
                          )
                        ) : (
                          <span style={{ fontSize: 12, color: 'var(--text-faint)' }}>
                            点击增删该路由组使用的内置服务规则集
                          </span>
                        )}
                      </div>
                      {serviceCatalog.length > 0 ? (
                        <button
                          type="button"
                          onClick={() => setServicesEditing((v) => !v)}
                          className="v-btn v-btn-default v-btn-sm"
                          style={{ height: 28, padding: '0 10px', flex: 'none' }}
                        >
                          <span className="v-text-cap">{servicesEditing ? '完成' : '编辑'}</span>
                        </button>
                      ) : null}
                    </div>
                    {servicesEditing ? (
                      <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                        {serviceCatalog.map((svc) => {
                          const active = selected.services.some((s) => s.id === svc.id)
                          const otherOwner = serviceOwnerMap.get(svc.id)
                          return (
                            <button
                              key={svc.id}
                              type="button"
                              disabled={busy === `services:${selected.id}`}
                              onClick={() => void toggleRouteService(selected, svc.id)}
                              title={otherOwner ? `当前也在「${otherOwner}」组中` : undefined}
                              style={{
                                height: 28,
                                padding: '0 10px',
                                borderRadius: 6,
                                fontSize: 12,
                                display: 'inline-flex',
                                alignItems: 'center',
                                gap: 5,
                                cursor: busy === `services:${selected.id}` ? 'wait' : 'pointer',
                                background: active ? 'var(--accent-soft)' : 'var(--surface)',
                                border: active ? '1px solid var(--accent)' : '1px solid var(--border-strong)',
                                color: active ? 'var(--accent-ink)' : 'var(--text-muted)',
                              }}
                            >
                              {active ? <Check size={12} style={{ flexShrink: 0 }} /> : null}
                              <span className="v-text-cap">{svc.name}</span>
                            </button>
                          )
                        })}
                      </div>
                    ) : null}
                  </div>
                ) : null}

                <div style={{ padding: `16px ${padX}px`, display: 'flex', flexDirection: 'column', gap: 12 }}>
                  {selected.rules.length > 0 ? (
                    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
                      <span style={{ fontSize: 12, color: 'var(--text-faint)' }}>
                        按列表顺序自上而下匹配，越靠前越优先
                      </span>
                      <SearchInput
                        compact
                        value={ruleSearch}
                        onChange={setRuleSearch}
                        placeholder="搜索规则…"
                        style={{ width: 200 }}
                      />
                    </div>
                  ) : null}

                  {filteredRules.length === 0 ? (
                    <Empty>{selected.rules.length === 0 ? '还没有自定义分流规则。' : '没有匹配的规则。'}</Empty>
                  ) : (
                    <div className="v-group-list">
                      {filteredRules.map((rule, index) => (
                        <div
                          key={rule.id}
                          className="v-row"
                          style={{
                            display: 'grid',
                            gridTemplateColumns: '1fr auto 28px',
                            gap: 10,
                            alignItems: 'center',
                            padding: '8px 12px',
                            borderBottom: index === filteredRules.length - 1 ? 'none' : '1px solid var(--border)',
                          }}
                        >
                          <div style={{ display: 'flex', flexDirection: 'column', gap: 2, minWidth: 0 }}>
                            <MiddleTruncate
                              text={rule.text}
                              tailChars={16}
                              className="mono selectable"
                              style={{
                                fontSize: 12,
                                color: rule.disabled ? 'var(--text-faint)' : 'var(--text)',
                              }}
                            />
                            {rule.shadowedReason ? (
                              <span style={{ fontSize: 11, color: 'var(--warn)' }}>
                                被更靠前的规则覆盖：{rule.shadowedReason}
                              </span>
                            ) : null}
                          </div>
                          <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                            {selected.action === 'reject' ? (
                              selected.rejectDrop ? (
                                <Pill colour="var(--warn)" title="整组已开启静音丢弃">
                                  跟随 DROP
                                </Pill>
                              ) : (
                                <button
                                  type="button"
                                  disabled={busy === `rule:drop:${rule.id}`}
                                  title="点击切换 REJECT（立即断开）/ REJECT-DROP（静音丢弃）"
                                  onClick={() =>
                                    void act(`rule:drop:${rule.id}`, async () => {
                                      await api.patchRule(selected.id, rule.id, { drop: !rule.drop })
                                    })
                                  }
                                  className="v-btn v-btn-sm v-btn-default mono"
                                  style={{
                                    height: 22,
                                    padding: '0 7px',
                                    fontSize: 10.5,
                                    color: rule.drop ? 'var(--warn)' : 'var(--text-muted)',
                                    borderColor: rule.drop ? 'color-mix(in srgb, var(--warn) 45%, transparent)' : undefined,
                                  }}
                                >
                                  <span className="v-text-cap">{rule.drop ? 'REJECT-DROP' : 'REJECT'}</span>
                                </button>
                              )
                            ) : null}
                            <Pill colour={rule.disabled ? 'var(--text-faint)' : undefined}>{rule.type}</Pill>
                          </div>
                          <button
                            type="button"
                            title="删除规则"
                            onClick={() =>
                              void act(`rule:${rule.id}`, async () => {
                                await api.deleteRule(selected.id, rule.id)
                                showToast('ok', '已删除规则', {
                                  label: '撤销',
                                  onClick: async () => {
                                    try {
                                      await api.addRule(selected.id, rule.text, Boolean(rule.drop))
                                      showToast('ok', '已恢复规则')
                                    } catch (error) {
                                      showToast('error', error instanceof Error ? error.message : '恢复规则失败')
                                    }
                                  },
                                })
                              })
                            }
                            className="v-btn v-btn-ghost v-btn-sm v-btn-icon"
                          >
                            <Trash2 size={13} />
                          </button>
                        </div>
                      ))}
                    </div>
                  )}

                </div>

                {/* Distinct Add-Rule Footer */}
                <div
                  style={{
                    padding: `14px ${padX}px`,
                    borderTop: '1px solid var(--border)',
                    background: 'color-mix(in srgb, var(--bg) 55%, var(--surface))',
                    display: 'flex',
                    flexDirection: 'column',
                    gap: 10,
                  }}
                >
                  <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
                    <span className="v-text-cap" style={{ fontSize: 12, lineHeight: 1.2, color: 'var(--text-muted)', minWidth: 56, flex: 'none' }}>快捷前缀</span>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                      {RULE_PREFIXES.map((prefix) => (
                        <button
                          key={prefix}
                          type="button"
                          onClick={() => {
                            setRuleDraft((prev) => {
                              const stripped = prev.replace(/^(DOMAIN-SUFFIX|DOMAIN-KEYWORD|DOMAIN|IP-CIDR),/i, '')
                              return prefix + stripped
                            })
                            ruleInputRef.current?.focus()
                          }}
                          className="v-btn v-btn-ghost v-btn-sm mono"
                          style={{
                            height: 22,
                            fontSize: 10.5,
                            padding: '0 7px',
                            background: 'var(--surface)',
                            borderColor: 'var(--border)',
                            color: 'var(--text-muted)',
                            fontWeight: 500,
                          }}
                        >
                          <span className="v-text-cap">{prefix.replace(',', '')}</span>
                        </button>
                      ))}
                    </div>
                  </div>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                    <input
                      ref={ruleInputRef}
                      className="v-input mono"
                      style={{ flex: 1, background: 'var(--surface)' }}
                        placeholder="DOMAIN-SUFFIX,example.com 或 DOMAIN,www.example.com"
                        value={ruleDraft}
                        spellCheck={false}
                        onChange={(event) => setRuleDraft(event.target.value)}
                        onKeyDown={(event) => {
                          if (event.key !== 'Enter') return
                          const text = ruleDraft.trim()
                          if (!text) return
                          void act(
                            'rule:add',
                            async () => {
                              await api.addRule(selected.id, text, selected.action === 'reject' && !selected.rejectDrop && ruleDropDraft)
                              setRuleDraft('')
                            },
                            '已添加规则',
                          )
                        }}
                      />
                      {selected.action === 'reject' && !selected.rejectDrop ? (
                        <label
                          style={{
                            display: 'inline-flex',
                            alignItems: 'center',
                            gap: 5,
                            fontSize: 12,
                            color: 'var(--text-muted)',
                            cursor: 'pointer',
                            whiteSpace: 'nowrap',
                          }}
                          title="新规则编译为 REJECT-DROP（静音丢弃）"
                        >
                          <Checkbox
                            checked={ruleDropDraft}
                            onChange={setRuleDropDraft}
                            ariaLabel="静音丢弃"
                          />
                          <span>静音丢弃</span>
                        </label>
                      ) : null}
                      <Button
                        variant="primary"
                        loading={busy === 'rule:add'}
                        disabled={!ruleDraft.trim()}
                        onClick={() => {
                          const text = ruleDraft.trim()
                          if (!text) return
                          void act(
                            'rule:add',
                            async () => {
                              await api.addRule(selected.id, text, selected.action === 'reject' && !selected.rejectDrop && ruleDropDraft)
                              setRuleDraft('')
                            },
                            '已添加规则',
                          )
                        }}
                      >
                        <Plus size={13} />
                        添加规则
                      </Button>
                    </div>
                  </div>
                </div>
            ) : null}

            {/* Sub-Tab 3: Per-App Rules & External Rule Sets */}
            {effectiveSubTab === 'apps' ? (
              <div style={{ display: 'flex', flexDirection: 'column' }}>
                <div style={{ padding: `16px ${padX}px`, display: 'flex', flexDirection: 'column', gap: 12 }}>
                  <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
                    <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
                      <span style={{ fontSize: 13, fontWeight: 600 }}>全局按进程分流（{appRules.length}）</span>
                      <span style={{ fontSize: 11.5, color: 'var(--text-faint)' }}>
                        按程序优先级在全局最高位命中（适用于所有路由组）
                      </span>
                    </div>
                    <Pill>仅本机 · 不参与同步</Pill>
                  </div>
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                    {appRules.length === 0 ? (
                      <Empty>还没有按进程分流的规则；所有程序默认按域名规则匹配。</Empty>
                    ) : (
                      <div className="v-group-list">
                        {appRules.map((rule, index) => (
                          <div
                            key={rule.process}
                            className="v-row"
                            style={{
                              display: 'grid',
                              gridTemplateColumns: '1fr auto 28px',
                              gap: 10,
                              alignItems: 'center',
                              padding: '8px 12px',
                              borderBottom: index === appRules.length - 1 ? 'none' : '1px solid var(--border)',
                            }}
                          >
                            <MiddleTruncate
                              text={rule.process}
                              tailChars={14}
                              title={rule.process}
                              className="mono selectable"
                              style={{ fontSize: 12 }}
                            />
                            <Pill>{routes.find((r) => r.id === rule.groupId)?.name ?? rule.groupId}</Pill>
                            <button
                              type="button"
                              title="删除进程规则"
                              onClick={() => void removeAppRule(rule)}
                              className="v-btn v-btn-ghost v-btn-sm v-btn-icon"
                            >
                              <Trash2 size={13} />
                            </button>
                          </div>
                        ))}
                      </div>
                    )}

                    <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                      <input
                        className="v-input mono"
                        style={{ flex: '1 1 180px', maxWidth: 240 }}
                        placeholder="进程可执行文件名，如 cursor.exe"
                        value={appProcess}
                        spellCheck={false}
                        onChange={(event) => setAppProcess(event.target.value)}
                        onKeyDown={(event) => {
                          if (event.key === 'Enter' && appProcess.trim()) void addAppRule()
                        }}
                      />
                      <Select
                        value={appGroup || selected.id}
                        onChange={(event) => setAppGroup(event.target.value)}
                        style={{ width: 160 }}
                      >
                        {routes.map((route) => (
                          <option key={route.id} value={route.id}>
                            {route.name}
                          </option>
                        ))}
                      </Select>
                      <Button
                        variant="primary"
                        loading={busy === 'app:add'}
                        disabled={!appProcess.trim()}
                        onClick={() => void addAppRule()}
                      >
                        <Plus size={13} />
                        添加进程规则
                      </Button>
                    </div>
                  </div>
                </div>

                <div style={{ padding: `16px ${padX}px`, borderTop: '1px solid var(--border)', display: 'flex', flexDirection: 'column', gap: 12 }}>
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
                    <span style={{ fontSize: 13, fontWeight: 600 }}>外部规则集（{selected.ruleSets.length}）</span>
                    <span style={{ fontSize: 11.5, color: 'var(--text-faint)' }}>
                      远程规则列表拉取后自动编译为高性能 .mrs 格式
                    </span>
                  </div>
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                    {selected.ruleSets.length === 0 ? (
                      <Empty>当前路由组还没有外部规则集。</Empty>
                    ) : (
                      <div className="v-group-list">
                        {selected.ruleSets.map((set, index) => (
                          <div
                            key={set.id}
                            className="v-row"
                            style={{
                              display: 'grid',
                              gridTemplateColumns: '1fr auto auto',
                              gap: 8,
                              alignItems: 'center',
                              padding: '9px 12px',
                              borderBottom: index === selected.ruleSets.length - 1 ? 'none' : '1px solid var(--border)',
                            }}
                          >
                            <div style={{ display: 'flex', flexDirection: 'column', gap: 2, minWidth: 0 }}>
                              <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                                <span style={{ fontSize: 12.5, fontWeight: 550 }}>{set.name}</span>
                                {!set.enabled ? <Pill colour="var(--text-faint)">已停用</Pill> : null}
                              </div>
                              <span className="tnum" style={{ fontSize: 11, color: 'var(--text-faint)' }}>
                                {set.ruleCount} 条规则{set.skipped > 0 ? ` · 跳过 ${set.skipped}` : ''}
                              </span>
                              {set.lastError ? (
                                <span className="selectable" style={{ fontSize: 11, color: 'var(--danger)' }}>
                                  {set.lastError}
                                </span>
                              ) : null}
                            </div>
                            <Button
                              small
                              loading={busy === `set:${set.id}`}
                              onClick={() => void act(`set:${set.id}`, () => api.refreshRuleSet(set.id), '已刷新规则集')}
                            >
                              <RefreshCw size={12} />
                              刷新
                            </Button>
                            <Button
                              small
                              variant="danger"
                              disabled={busy === `set:${set.id}`}
                              onClick={() => setConfirmDelSet({ id: set.id, name: set.name })}
                            >
                              <Trash2 size={12} />
                              删除
                            </Button>
                          </div>
                        ))}
                      </div>
                    )}

                    <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                      <input
                        className="v-input"
                        style={{ flex: '0 1 160px' }}
                        placeholder="规则集名称"
                        value={setName}
                        onChange={(event) => setSetName(event.target.value)}
                      />
                      <input
                        className="v-input mono"
                        style={{ flex: '1 1 240px' }}
                        placeholder="规则列表 URL"
                        value={setUrl}
                        spellCheck={false}
                        onChange={(event) => setSetUrl(event.target.value)}
                        onKeyDown={(event) => {
                          if (event.key === 'Enter' && setName.trim() && setUrl.trim()) {
                            void act(
                              'set:add',
                              async () => {
                                await api.addRuleSet({
                                  name: setName.trim(),
                                  groupId: selected.id,
                                  url: setUrl.trim(),
                                  enabled: true,
                                })
                                setSetName('')
                                setSetUrl('')
                              },
                              '已添加规则集',
                            )
                          }
                        }}
                      />
                      <Button
                        variant="primary"
                        loading={busy === 'set:add'}
                        disabled={!setName.trim() || !setUrl.trim()}
                        onClick={() =>
                          void act(
                            'set:add',
                            async () => {
                              await api.addRuleSet({
                                name: setName.trim(),
                                groupId: selected.id,
                                url: setUrl.trim(),
                                enabled: true,
                              })
                              setSetName('')
                              setSetUrl('')
                            },
                            '已添加规则集',
                          )
                        }
                      >
                        <Plus size={13} />
                        添加规则集
                      </Button>
                    </div>
                  </div>
                </div>
              </div>
            ) : null}
          </div>
        ) : null}
      </div>

      <ConfirmDialog
        open={Boolean(confirmDelSet)}
        title="删除外部规则集"
        message={confirmDelSet ? `确定删除规则集「${confirmDelSet.name}」吗？` : ''}
        confirmLabel="删除"
        onCancel={() => setConfirmDelSet(null)}
        onConfirm={() => {
          if (!confirmDelSet) return
          const target = confirmDelSet
          setConfirmDelSet(null)
          void act(`set:${target.id}`, () => api.deleteRuleSet(target.id), '已删除规则集')
        }}
      />
    </div>
  )
}

function splitProviders(text: string): string[] {
  return text
    .split(/[,\s]+/)
    .map((part) => part.trim())
    .filter(Boolean)
}

function NodeSelectionEditor({ route, padX = 18 }: { route: RouteView; padX?: number }) {
  const showToast = useUIStore((state) => state.showToast)
  const [mode, setMode] = useState<'all' | 'include' | 'exclude'>((route.selectionMode as 'all' | 'include' | 'exclude') || 'all')
  const [selected, setSelected] = useState<string[]>(route.selectedNodes)
  const [search, setSearch] = useState('')
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const [include, setInclude] = useState(route.includeFilter)
  const [exclude, setExclude] = useState(route.excludeFilter)
  const [regex, setRegex] = useState(route.filterRegex)
  const [providers, setProviders] = useState(route.providerFilter.join(', '))
  const [preview, setPreview] = useState<RouteFilterPreview | null>(null)
  const [saving, setSaving] = useState(false)

  const pool = route.poolNodes
  const poolNames = useMemo(() => new Set(pool.map((node) => node.name)), [pool])
  const stale = useMemo(() => selected.filter((name) => !poolNames.has(name)), [selected, poolNames])
  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase()
    return q ? pool.filter((node) => node.name.toLowerCase().includes(q)) : pool
  }, [pool, search])

  useEffect(() => {
    let cancelled = false
    const timer = window.setTimeout(async () => {
      try {
        const result = await api.previewRouteFilter({
          groupId: route.id,
          selectionMode: mode,
          selectedNodes: selected,
          includeFilter: include,
          excludeFilter: exclude,
          filterRegex: regex,
          providerFilter: splitProviders(providers),
        })
        if (!cancelled) setPreview(result)
      } catch {
        if (!cancelled) setPreview(null)
      }
    }, 300)
    return () => {
      cancelled = true
      window.clearTimeout(timer)
    }
  }, [route.id, mode, selected, include, exclude, regex, providers])

  const toggle = (name: string) =>
    setSelected((prev) => (prev.includes(name) ? prev.filter((x) => x !== name) : [...prev, name]))
  const selectVisible = () => setSelected((prev) => Array.from(new Set([...prev, ...filtered.map((n) => n.name)])))
  const invertVisible = () =>
    setSelected((prev) => {
      const set = new Set(prev)
      for (const node of filtered) {
        if (set.has(node.name)) set.delete(node.name)
        else set.add(node.name)
      }
      return Array.from(set)
    })
  const clearStale = () => setSelected((prev) => prev.filter((name) => poolNames.has(name)))

  const validSelected = selected.filter((name) => poolNames.has(name))
  const zeroHit = !!preview && preview.known && preview.total > 0 && preview.matched === 0
  const hasNarrowing = mode !== 'all' || include.trim() !== '' || exclude.trim() !== ''
  const includeEmpty = mode === 'include' && validSelected.length === 0
  const blocked = includeEmpty || (zeroHit && hasNarrowing)

  const save = async () => {
    if (blocked) {
      showToast('error', includeEmpty ? '只选模式请至少勾选一个有效节点' : '当前筛选命中 0 个节点，禁止保存')
      return
    }
    setSaving(true)
    try {
      await api.setRouteFilters(route.id, {
        selectionMode: mode,
        selectedNodes: selected,
        includeFilter: include,
        excludeFilter: exclude,
        filterRegex: regex,
        providerFilter: splitProviders(providers),
      })
      showToast('ok', '节点池筛选已保存')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '保存失败')
    } finally {
      setSaving(false)
    }
  }

  return (
    <div style={{ padding: `16px ${padX}px`, display: 'flex', flexDirection: 'column', gap: 12 }}>
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap' }}>
          <SegmentedControl
            value={mode}
            options={[
              { value: 'all', label: '全部节点' },
              { value: 'include', label: '只选节点' },
              { value: 'exclude', label: '排除节点' },
            ]}
            onChange={setMode}
          />
          <span style={{ fontSize: 12, color: 'var(--text-muted)' }}>
            {mode === 'all'
              ? '使用所有可用订阅源的节点'
              : mode === 'include'
                ? `仅保留勾选的节点 · 已勾选 ${validSelected.length}`
                : `剔除勾选的节点 · 已排除 ${validSelected.length}`}
          </span>
        </div>

        {mode !== 'all' ? (
          <>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <SearchInput
                compact
                value={search}
                onChange={setSearch}
                placeholder="搜索节点名…"
                style={{ flex: '0 1 240px' }}
              />
              <Button small onClick={selectVisible}>
                全选当前
              </Button>
              <Button small onClick={invertVisible}>
                反选当前
              </Button>
              {stale.length > 0 ? (
                <Button small variant="danger" onClick={clearStale}>
                  清理 {stale.length} 个已失效
                </Button>
              ) : null}
              <span style={{ flex: 1 }} />
              <span className="tnum" style={{ fontSize: 11.5, color: 'var(--text-faint)' }}>
                共 {pool.length} · 显示 {filtered.length}
              </span>
            </div>

            <div className="v-group-list" style={{ maxHeight: 280, overflowY: 'auto' }}>
              {stale.map((name) => (
                <div
                  key={`stale:${name}`}
                  onClick={() => toggle(name)}
                  className="v-row"
                  style={{
                    display: 'flex',
                    alignItems: 'center',
                    gap: 8,
                    padding: '6px 10px',
                    borderBottom: '1px solid var(--border)',
                    cursor: 'pointer',
                  }}
                >
                  <Checkbox checked onChange={() => toggle(name)} />
                  <span
                    className="mono"
                    style={{
                      fontSize: 11.5,
                      color: 'var(--text-faint)',
                      textDecoration: 'line-through',
                      flex: 1,
                      overflow: 'hidden',
                      textOverflow: 'ellipsis',
                      whiteSpace: 'nowrap',
                    }}
                  >
                    {name}
                  </span>
                  <Pill colour="var(--warn)">已失效</Pill>
                </div>
              ))}

              {filtered.length === 0 ? (
                <div style={{ padding: 14, fontSize: 12, color: 'var(--text-faint)', textAlign: 'center' }}>
                  {pool.length === 0 ? '引擎尚未上报节点，请先刷新订阅或稍后查看。' : '没有匹配的节点'}
                </div>
              ) : (
                filtered.map((node, index) => {
                  const isChecked = selected.includes(node.name)
                  const code = resolveCountryCode(node)
                  return (
                    <div
                      key={node.name}
                      onClick={() => toggle(node.name)}
                      className="v-row"
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        gap: 8,
                        padding: '6px 10px',
                        borderBottom: index === filtered.length - 1 ? 'none' : '1px solid var(--border)',
                        cursor: 'pointer',
                      }}
                    >
                      <Checkbox checked={isChecked} onChange={() => toggle(node.name)} />
                      <RegionFlag code={code} size={17} />
                      <span
                        title={node.name}
                        className="v-text-cap-ellipsis"
                        style={{
                          fontSize: 12,
                          lineHeight: 1.2,
                          flex: 1,
                          minWidth: 0,
                        }}
                      >
                        {cleanNodeDisplayName(node.name)}
                      </span>
                      <DelayBadge delay={node.delay} failed={node.failed} refused={node.refused} httpStatus={node.httpStatus} />
                    </div>
                  )
                })
              )}
            </div>
          </>
        ) : null}

        <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap', paddingTop: 4 }}>
          {preview?.error ? (
            <Pill colour="var(--danger)">规则无效：{preview.error}</Pill>
          ) : preview ? (
            <Pill colour={blocked ? 'var(--danger)' : 'var(--ok)'}>
              {preview.known ? `命中 ${preview.matched} / ${preview.total} 个节点` : '暂未上报节点'}
              {preview.missing.length > 0 ? ` · 失效 ${preview.missing.length}` : ''}
              {blocked ? (includeEmpty ? ' · 请至少勾选 1 个节点' : ' · 命中为 0 禁止保存') : ''}
            </Pill>
          ) : (
            <span style={{ fontSize: 11.5, color: 'var(--text-faint)' }}>实时预览命中节点数量</span>
          )}
          <span style={{ flex: 1 }} />
          <Button small variant="ghost" onClick={() => setAdvancedOpen((open) => !open)}>
            {advancedOpen ? '收起高级匹配' : '高级关键词/正则'}
          </Button>
          <Button small variant="primary" loading={saving} disabled={blocked} onClick={() => void save()}>
            保存筛选
          </Button>
        </div>

        {advancedOpen ? (
          <div
            style={{
              display: 'flex',
              flexDirection: 'column',
              gap: 8,
              padding: 10,
              borderRadius: 8,
              background: 'var(--bg)',
              border: '1px solid var(--border)',
            }}
          >
            <span style={{ fontSize: 11.5, color: 'var(--text-faint)' }}>
              高级匹配会在上方勾选结果的基础上进一步过滤
            </span>
            <div style={{ display: 'grid', gridTemplateColumns: '68px 1fr', gap: 8, alignItems: 'center' }}>
              <span style={{ fontSize: 12, color: 'var(--text-muted)' }}>只选词</span>
              <input
                className="v-input"
                placeholder="关键词，空格或逗号分隔"
                value={include}
                spellCheck={false}
                onChange={(event) => setInclude(event.target.value)}
              />
              <span style={{ fontSize: 12, color: 'var(--text-muted)' }}>排除词</span>
              <input
                className="v-input"
                placeholder="例如：剩余流量 到期 官网"
                value={exclude}
                spellCheck={false}
                onChange={(event) => setExclude(event.target.value)}
              />
              <span style={{ fontSize: 12, color: 'var(--text-muted)' }}>来源限定</span>
              <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
                <input
                  className="v-input"
                  style={{ flex: 1 }}
                  placeholder="限定参与的订阅源名称（留空=全部）"
                  value={providers}
                  spellCheck={false}
                  onChange={(event) => setProviders(event.target.value)}
                />
                <label style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 12, cursor: 'pointer', whiteSpace: 'nowrap' }}>
                  <Switch checked={regex} onChange={setRegex} />
                  正则模式
                </label>
              </div>
            </div>
          </div>
        ) : null}
    </div>
  )
}
