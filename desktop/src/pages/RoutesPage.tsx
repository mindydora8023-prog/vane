/**
 * Routes: the order, the rules, and where an address would go.
 *
 * Two columns, because the two things a user does here are "reorder the groups" and
 * "edit one group". A single scrolling list would hide the second behind the first.
 *
 * The lock control says what it can and cannot do. Under a system proxy an exit lock
 * is a promise the machine cannot keep - an application that ignores the proxy still
 * leaves - so the switch records the intent and the notice says the rest.
 */

import { useCallback, useEffect, useMemo, useState, type CSSProperties } from 'react'
import type { Action, AppRule, Policy, RouteFilterPreview, RuleTestResult, RouteView } from '../api/types'
import { api } from '../api/client'
import { useSnapshotStore, useUIStore } from '../store/stores'
import { Button, Empty, Pill, Section, inputStyle } from '../components/primitives'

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

const POLICIES: Policy[] = ['auto', 'fallback', 'fixed']

export function RoutesPage() {
  const routes = useSnapshotStore((state) => state.snapshot?.routes ?? [])
  const lockWarning = useSnapshotStore((state) => state.snapshot?.lockWarning ?? '')
  const showToast = useUIStore((state) => state.showToast)

  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [host, setHost] = useState('')
  const [result, setResult] = useState<RuleTestResult | null>(null)
  const [testing, setTesting] = useState(false)
  const [ruleDraft, setRuleDraft] = useState('')
  const [setName, setSetName] = useState('')
  const [setUrl, setSetUrl] = useState('')
  const [busy, setBusy] = useState<string | null>(null)

  // Per-app rules are local.json's, so they are read from the settings rather than from
  // the compiled snapshot: they are a fact about this machine, not about the config.
  const [appRules, setAppRules] = useState<AppRule[]>([])
  const [appProcess, setAppProcess] = useState('')
  const [appGroup, setAppGroup] = useState('')

  const reloadAppRules = useCallback(async () => {
    try {
      setAppRules(await api.appRules())
    } catch {
      // A read failure leaves the list as it was; the add and delete paths report their
      // own errors, and an empty table would suggest the rules were lost.
    }
  }, [])

  useEffect(() => {
    void reloadAppRules()
  }, [reloadAppRules])

  const selected = useMemo(() => {
    if (routes.length === 0) return null
    return routes.find((route) => route.id === selectedId) ?? routes[0] ?? null
  }, [routes, selectedId])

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
      // The API wants a host or URL; a bare host is the common case and it accepts one.
      setResult(await api.testAddress(address))
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '测试失败')
      setResult(null)
    } finally {
      setTesting(false)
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
      else showToast('ok', locked ? '已锁定出口' : '已解除锁定')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '修改锁定失败')
    } finally {
      setBusy(null)
    }
  }

  /** addAppRule sends one program's traffic to one route group, on this device only. */
  const addAppRule = async () => {
    const process = appProcess.trim()
    if (!process) return
    const groupId = appGroup || routes[0]?.id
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

  /** removeAppRule deletes one program's rule. */
  const removeAppRule = async (process: string) => {
    setBusy(`app:${process}`)
    try {
      await api.deleteAppRule(process)
      await reloadAppRules()
      showToast('ok', `已删除 ${process} 的规则`)
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '删除失败')
    } finally {
      setBusy(null)
    }
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
      {/* The address test sits above the workspace: it answers a question about the
          rules as a whole, not about the selected group. */}
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          gap: 7,
          padding: '7px 10px',
          border: '1px solid var(--border)',
          borderRadius: 6,
          background: 'var(--surface)',
          flexWrap: 'wrap',
        }}
      >
        <span style={{ fontSize: 11.5, color: 'var(--text-muted)', flex: 'none' }}>测试地址</span>
        <input
          style={{ ...inputStyle, flex: '0 1 260px' }}
          placeholder="例如 www.google.com 或 api.github.com:443"
          value={host}
          spellCheck={false}
          onChange={(event) => setHost(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === 'Enter') void test()
          }}
        />
        <Button small disabled={!host.trim() || testing} onClick={() => void test()}>
          {testing ? '测试中…' : '测试'}
        </Button>

        {result ? (
          <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap', fontSize: 11 }}>
            <span style={{ color: 'var(--text-faint)' }}>→</span>
            {result.matched ? (
              <>
                <Pill title={result.matched.source}>{result.matched.rule}</Pill>
                <span style={{ color: 'var(--text-faint)' }}>来自 {result.matched.source}</span>
              </>
            ) : (
              <Pill colour="var(--warn)">未命中任何规则</Pill>
            )}
            <span style={{ color: 'var(--text-faint)' }}>·</span>
            <Pill colour={ACTION_COLOUR[result.action]}>{ACTION_LABEL[result.action]}</Pill>
            {result.groupName ? <span>{result.groupName}</span> : null}
            {result.outbound ? (
              <span className="mono selectable" style={{ color: 'var(--text-muted)' }}>
                {result.outbound}
              </span>
            ) : null}
            {result.note ? <span style={{ color: 'var(--text-faint)' }}>{result.note}</span> : null}
          </div>
        ) : (
          <span style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
            用当前规则判断一个地址会走哪条路由。
          </span>
        )}
      </div>

      <div style={{ display: 'grid', gridTemplateColumns: '260px 1fr', gap: 10, alignItems: 'start' }}>
        {/* Left: priority. The list order is the priority. */}
        <Section title="优先级" bodyStyle={{ padding: 0 }}>
          {routes.length === 0 ? (
            <Empty>还没有路由组。</Empty>
          ) : (
            routes.map((route, index) => {
              const active = selected?.id === route.id
              return (
                <div
                  key={route.id}
                  onClick={() => setSelectedId(route.id)}
                  style={{
                    display: 'grid',
                    gridTemplateColumns: '18px 1fr 34px',
                    gap: 5,
                    alignItems: 'center',
                    padding: '5px 8px',
                    borderBottom: index === routes.length - 1 ? 'none' : '1px solid var(--border)',
                    background: active ? 'var(--accent-soft)' : 'transparent',
                    cursor: 'pointer',
                  }}
                >
                  <span className="tnum" style={{ fontSize: 10, color: 'var(--text-faint)' }}>
                    {index + 1}
                  </span>
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 1, minWidth: 0 }}>
                    <span
                      style={{
                        fontSize: 11.5,
                        color: active ? 'var(--accent)' : 'var(--text)',
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                        whiteSpace: 'nowrap',
                      }}
                    >
                      {route.name}
                    </span>
                    <span style={{ display: 'flex', alignItems: 'center', gap: 4 }}>
                      <span style={{ fontSize: 10, color: ACTION_COLOUR[route.action] }}>
                        {ACTION_LABEL[route.action]}
                      </span>
                      <span style={{ fontSize: 10, color: 'var(--text-faint)' }}>
                        {POLICY_LABEL[route.policy]} · {route.ruleCount} 规则
                      </span>
                      {route.locked ? (
                        <span style={{ fontSize: 10, color: route.lockEffective ? 'var(--ok)' : 'var(--warn)' }}>
                          {route.lockEffective ? '已锁' : '锁未生效'}
                        </span>
                      ) : null}
                    </span>
                  </div>
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 1 }}>
                    <button
                      type="button"
                      title="提高优先级"
                      disabled={index === 0 || busy === 'reorder'}
                      onClick={(event) => {
                        event.stopPropagation()
                        void reorder(index, index - 1)
                      }}
                      style={arrowStyle(index === 0)}
                    >
                      ▲
                    </button>
                    <button
                      type="button"
                      title="降低优先级"
                      disabled={index === routes.length - 1 || busy === 'reorder'}
                      onClick={(event) => {
                        event.stopPropagation()
                        void reorder(index, index + 1)
                      }}
                      style={arrowStyle(index === routes.length - 1)}
                    >
                      ▼
                    </button>
                  </div>
                </div>
              )
            })
          )}
        </Section>

        {/* Right: the selected group. */}
        {selected ? (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
            <Section
              title={selected.name}
              right={
                <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                  <Pill colour={ACTION_COLOUR[selected.action]}>{ACTION_LABEL[selected.action]}</Pill>
                  {selected.builtin ? <Pill>内置</Pill> : null}
                </div>
              }
            >
              <div style={{ display: 'flex', flexDirection: 'column', gap: 9 }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
                  <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>策略</span>
                  <div style={{ display: 'flex', border: '1px solid var(--border)', borderRadius: 4, overflow: 'hidden' }}>
                    {POLICIES.map((policy) => {
                      const active = selected.policy === policy
                      return (
                        <button
                          key={policy}
                          type="button"
                          onClick={() => void setPolicy(selected, policy)}
                          disabled={busy === `policy:${selected.id}` || selected.action !== 'proxy'}
                          style={{
                            padding: '2px 10px',
                            fontSize: 11,
                            cursor: selected.action === 'proxy' ? 'pointer' : 'not-allowed',
                            background: active ? 'var(--accent-soft)' : 'transparent',
                            color: active ? 'var(--accent)' : 'var(--text-muted)',
                            border: 'none',
                            borderRight: policy === 'fixed' ? 'none' : '1px solid var(--border)',
                            fontWeight: active ? 600 : 400,
                            opacity: selected.action === 'proxy' ? 1 : 0.5,
                          }}
                        >
                          {POLICY_LABEL[policy]}
                        </button>
                      )
                    })}
                  </div>

                  <span style={{ width: 1, height: 14, background: 'var(--border)' }} />

                  <label style={{ display: 'inline-flex', alignItems: 'center', gap: 5, fontSize: 11, cursor: 'pointer' }}>
                    <input
                      type="checkbox"
                      checked={selected.locked}
                      disabled={busy === `lock:${selected.id}`}
                      onChange={(event) => void setLock(selected, event.target.checked)}
                    />
                    锁定出口
                  </label>
                  {selected.locked ? (
                    selected.lockEffective ? (
                      <Pill colour="var(--ok)">已锁定并生效</Pill>
                    ) : (
                      <Pill colour="var(--warn)" title={selected.lockWarning}>
                        锁定未生效
                      </Pill>
                    )
                  ) : null}

                  {selected.currentNode ? (
                    <span className="tnum" style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
                      当前 {selected.currentNode}
                      {selected.currentDelay > 0 ? ` · ${selected.currentDelay}ms` : ''}
                    </span>
                  ) : null}
                </div>

                {selected.locked && !selected.lockEffective ? (
                  <p style={{ margin: 0, fontSize: 10.5, lineHeight: 1.55, color: 'var(--warn)' }}>
                    {selected.lockWarning ||
                      lockWarning ||
                      '系统代理模式下出口锁定无法阻止应用绕过代理直连；只有 TUN 模式才能宣称全量防泄漏。'}
                  </p>
                ) : null}

                {selected.services.length > 0 ? (
                  <div style={{ display: 'flex', alignItems: 'center', gap: 5, flexWrap: 'wrap' }}>
                    <span style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>内置服务</span>
                    {selected.services.map((service) => (
                      <Pill key={service.id}>{service.name}</Pill>
                    ))}
                  </div>
                ) : null}
              </div>
            </Section>

            {selected.action === 'proxy' ? <NodeSelectionEditor key={selected.id} route={selected} /> : null}

            <Section
              title={`自定义规则（${selected.rules.length}）`}
              right={
                <span style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
                  按顺序匹配，越靠前越优先
                </span>
              }
            >
              <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
                {selected.rules.length === 0 ? (
                  <Empty>还没有自定义规则。</Empty>
                ) : (
                  <div style={{ display: 'flex', flexDirection: 'column' }}>
                    {selected.rules.map((rule) => (
                      <div
                        key={rule.id}
                        style={{
                          display: 'grid',
                          gridTemplateColumns: '1fr 58px 26px',
                          gap: 6,
                          alignItems: 'center',
                          padding: '3px 0',
                          borderBottom: '1px solid var(--border)',
                        }}
                      >
                        <div style={{ display: 'flex', flexDirection: 'column', gap: 1, minWidth: 0 }}>
                          <span
                            className="mono selectable"
                            style={{
                              fontSize: 11,
                              overflow: 'hidden',
                              textOverflow: 'ellipsis',
                              whiteSpace: 'nowrap',
                              color: rule.disabled ? 'var(--text-faint)' : 'var(--text)',
                            }}
                          >
                            {rule.text}
                          </span>
                          {rule.shadowedReason ? (
                            <span style={{ fontSize: 10, color: 'var(--warn)' }}>被更靠前的规则覆盖：{rule.shadowedReason}</span>
                          ) : null}
                        </div>
                        <Pill colour={rule.disabled ? 'var(--text-faint)' : undefined}>{rule.type}</Pill>
                        <button
                          type="button"
                          title="删除规则"
                          onClick={() =>
                            void act(`rule:${rule.id}`, () => api.deleteRule(selected.id, rule.id), '已删除规则')
                          }
                          style={iconButtonStyle}
                        >
                          ×
                        </button>
                      </div>
                    ))}
                  </div>
                )}

                <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                  <input
                    style={{ ...inputStyle, flex: '1 1 auto', fontFamily: 'var(--font-mono)', fontSize: 11 }}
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
                          await api.addRule(selected.id, text)
                          setRuleDraft('')
                        },
                        '已添加规则',
                      )
                    }}
                  />
                  <Button
                    small
                    disabled={!ruleDraft.trim() || busy === 'rule:add'}
                    onClick={() => {
                      const text = ruleDraft.trim()
                      if (!text) return
                      void act(
                        'rule:add',
                        async () => {
                          await api.addRule(selected.id, text)
                          setRuleDraft('')
                        },
                        '已添加规则',
                      )
                    }}
                  >
                    添加
                  </Button>
                </div>
              </div>
            </Section>

            <Section
              title="按进程分流（本机）"
              right={<span style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>local.json · 不参与同步</span>}
            >
              <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
                {appRules.length === 0 ? (
                  <Empty>还没有按进程的规则；所有程序都按域名规则走。</Empty>
                ) : (
                  <div style={{ display: 'flex', flexDirection: 'column' }}>
                    {appRules.map((rule) => (
                      <div
                        key={rule.process}
                        style={{
                          display: 'grid',
                          gridTemplateColumns: '1fr 110px 26px',
                          gap: 6,
                          alignItems: 'center',
                          padding: '3px 0',
                          borderBottom: '1px solid var(--border)',
                        }}
                      >
                        <span
                          className="mono selectable"
                          style={{ fontSize: 11, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}
                        >
                          {rule.process}
                        </span>
                        <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>
                          {routes.find((route) => route.id === rule.groupId)?.name ?? rule.groupId}
                        </span>
                        <button
                          type="button"
                          title="删除这条按进程的规则"
                          onClick={() => void removeAppRule(rule.process)}
                          style={iconButtonStyle}
                        >
                          ×
                        </button>
                      </div>
                    ))}
                  </div>
                )}

                <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                  <input
                    style={{ ...inputStyle, flex: '0 1 160px', fontFamily: 'var(--font-mono)' }}
                    placeholder="cursor.exe"
                    value={appProcess}
                    spellCheck={false}
                    onChange={(event) => setAppProcess(event.target.value)}
                  />
                  <select
                    value={appGroup || routes[0]?.id || ''}
                    onChange={(event) => setAppGroup(event.target.value)}
                    style={{ ...inputStyle, padding: '3px 6px', flex: '0 1 140px' }}
                  >
                    {routes.map((route) => (
                      <option key={route.id} value={route.id}>
                        {route.name}
                      </option>
                    ))}
                  </select>
                  <Button
                    small
                    disabled={!appProcess.trim() || busy === 'app:add'}
                    onClick={() => void addAppRule()}
                  >
                    添加
                  </Button>
                  <span style={{ fontSize: 10, color: 'var(--text-faint)' }}>
                    进程名匹配的是可执行文件名，Windows 上不区分大小写。
                  </span>
                </div>
              </div>
            </Section>

            <Section
              title={`外部规则集（${selected.ruleSets.length}）`}
              right={<span style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>拉取后转成 .mrs 落盘</span>}
            >
              <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
                {selected.ruleSets.length === 0 ? (
                  <Empty>还没有外部规则集。</Empty>
                ) : (
                  <div style={{ display: 'flex', flexDirection: 'column' }}>
                    {selected.ruleSets.map((set) => (
                      <div
                        key={set.id}
                        style={{
                          display: 'grid',
                          gridTemplateColumns: '1fr auto auto 26px',
                          gap: 6,
                          alignItems: 'center',
                          padding: '3px 0',
                          borderBottom: '1px solid var(--border)',
                        }}
                      >
                        <div style={{ display: 'flex', flexDirection: 'column', gap: 1, minWidth: 0 }}>
                          <span
                            style={{
                              fontSize: 11.5,
                              overflow: 'hidden',
                              textOverflow: 'ellipsis',
                              whiteSpace: 'nowrap',
                            }}
                          >
                            {set.name}
                            {!set.enabled ? <span style={{ marginLeft: 5, fontSize: 10, color: 'var(--text-faint)' }}>已停用</span> : null}
                          </span>
                          <span className="tnum" style={{ fontSize: 10, color: 'var(--text-faint)' }}>
                            {set.ruleCount} 条规则
                            {set.skipped > 0 ? ` · 跳过 ${set.skipped}` : ''}
                          </span>
                          {set.lastError ? (
                            <span style={{ fontSize: 10, color: 'var(--danger)' }} className="selectable">
                              {set.lastError}
                            </span>
                          ) : null}
                        </div>
                        <Button
                          small
                          disabled={busy === `set:${set.id}`}
                          onClick={() => void act(`set:${set.id}`, () => api.refreshRuleSet(set.id), '已刷新规则集')}
                        >
                          刷新
                        </Button>
                        <Button
                          small
                          variant="danger"
                          disabled={busy === `set:${set.id}`}
                          onClick={() => void act(`set:${set.id}`, () => api.deleteRuleSet(set.id), '已删除规则集')}
                        >
                          删除
                        </Button>
                        <span />
                      </div>
                    ))}
                  </div>
                )}

                <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                  <input
                    style={{ ...inputStyle, flex: '0 1 150px' }}
                    placeholder="名称"
                    value={setName}
                    onChange={(event) => setSetName(event.target.value)}
                  />
                  <input
                    style={{ ...inputStyle, flex: '1 1 220px' }}
                    placeholder="规则列表 URL"
                    value={setUrl}
                    spellCheck={false}
                    onChange={(event) => setSetUrl(event.target.value)}
                  />
                  <Button
                    small
                    disabled={!setName.trim() || !setUrl.trim() || busy === 'set:add'}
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
                    添加
                  </Button>
                </div>
              </div>
            </Section>
          </div>
        ) : null}
      </div>
    </div>
  )
}

/** splitProviders turns the comma/space list a user typed into an array. */
function splitProviders(text: string): string[] {
  return text
    .split(/[,\s]+/)
    .map((part) => part.trim())
    .filter(Boolean)
}

/**
 * NodeSelectionEditor is the primary way to pick a group's nodes: a mode switch
 * (all / include / exclude) and a real checkbox list of the provider's nodes.
 *
 * The search box only filters the list for quick finding; "select all" and "invert"
 * act on the current search result. The keyword/regex filters are still there, folded
 * into an "advanced" section that stays closed by default. A ticked node a refresh
 * removed is shown greyed as "已失效" with a one-click clear, and include mode with no
 * valid tick refuses to save.
 */
function NodeSelectionEditor({ route }: { route: RouteView }) {
  const showToast = useUIStore((state) => state.showToast)
  const [mode, setMode] = useState(route.selectionMode || 'all')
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
      showToast('error', includeEmpty ? '只选模式请至少勾选一个有效节点' : '当前选择命中 0 个节点，禁止保存')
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
      showToast('ok', '节点选择已保存')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '保存失败')
    } finally {
      setSaving(false)
    }
  }

  const modeLabel: Record<string, string> = { all: '全部节点', include: '只选节点', exclude: '排除节点' }

  return (
    <Section
      title="节点选择"
      right={<span style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>勾选式 · 实时命中预览</span>}
    >
      <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
          <div style={{ display: 'flex', border: '1px solid var(--border)', borderRadius: 4, overflow: 'hidden' }}>
            {(['all', 'include', 'exclude'] as const).map((value) => {
              const active = mode === value
              return (
                <button
                  key={value}
                  type="button"
                  onClick={() => setMode(value)}
                  style={{
                    padding: '3px 12px',
                    fontSize: 11,
                    border: 'none',
                    borderRight: value === 'exclude' ? 'none' : '1px solid var(--border)',
                    background: active ? 'var(--accent-soft)' : 'transparent',
                    color: active ? 'var(--accent)' : 'var(--text-muted)',
                    fontWeight: active ? 600 : 400,
                    cursor: 'pointer',
                  }}
                >
                  {modeLabel[value]}
                </button>
              )
            })}
          </div>
          {mode !== 'all' ? (
            <span style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
              {mode === 'include' ? '仅使用勾选的节点' : '勾选的节点将被排除'}
              {' · '}已勾选 {validSelected.length}
            </span>
          ) : (
            <span style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>使用所有参与来源的节点</span>
          )}
        </div>

        {mode !== 'all' ? (
          <>
            <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
              <input
                style={{ ...inputStyle, flex: '0 1 220px' }}
                placeholder="搜索节点名…"
                value={search}
                spellCheck={false}
                onChange={(event) => setSearch(event.target.value)}
              />
              <Button small onClick={selectVisible}>全选当前</Button>
              <Button small onClick={invertVisible}>反选当前</Button>
              {stale.length > 0 ? (
                <Button small variant="danger" onClick={clearStale}>
                  清理 {stale.length} 个已失效
                </Button>
              ) : null}
              <span style={{ flex: '1 1 auto' }} />
              <span style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
                共 {pool.length} 节点 · 当前显示 {filtered.length}
              </span>
            </div>

            <div
              style={{
                maxHeight: 220,
                overflowY: 'auto',
                border: '1px solid var(--border)',
                borderRadius: 4,
              }}
            >
              {stale.map((name) => (
                <label
                  key={`stale:${name}`}
                  style={{ display: 'flex', alignItems: 'center', gap: 7, padding: '3px 8px', borderBottom: '1px solid var(--border)', cursor: 'pointer' }}
                >
                  <input type="checkbox" checked onChange={() => toggle(name)} />
                  <span className="mono" style={{ fontSize: 11, color: 'var(--text-faint)', textDecoration: 'line-through', flex: '1 1 auto', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                    {name}
                  </span>
                  <Pill colour="var(--warn)">已失效</Pill>
                </label>
              ))}
              {filtered.length === 0 ? (
                <div style={{ padding: '8px', fontSize: 11, color: 'var(--text-faint)' }}>
                  {pool.length === 0 ? '引擎尚未上报节点，稍后刷新。' : '没有匹配的节点'}
                </div>
              ) : (
                filtered.map((node) => (
                  <label
                    key={node.name}
                    style={{ display: 'flex', alignItems: 'center', gap: 7, padding: '3px 8px', borderBottom: '1px solid var(--border)', cursor: 'pointer' }}
                  >
                    <input type="checkbox" checked={selected.includes(node.name)} onChange={() => toggle(node.name)} />
                    <span className="mono" style={{ fontSize: 11, flex: '1 1 auto', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                      {node.name}
                    </span>
                    {node.failed ? <Pill colour="var(--danger)">失败</Pill> : null}
                    <span className="tnum" style={{ fontSize: 10, color: node.delay > 0 ? 'var(--ok)' : 'var(--text-faint)' }}>
                      {node.delay > 0 ? `${node.delay}ms` : '—'}
                    </span>
                  </label>
                ))
              )}
            </div>
          </>
        ) : null}

        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
          {preview?.error ? (
            <span style={{ fontSize: 11, color: 'var(--danger)' }}>规则无效：{preview.error}</span>
          ) : preview ? (
            <span style={{ fontSize: 11, color: blocked ? 'var(--danger)' : 'var(--text-muted)' }}>
              {preview.known
                ? `命中 ${preview.matched} / ${preview.total} 个节点`
                : '引擎尚未上报节点，暂无法预览'}
              {preview.missing.length > 0 ? ` · 失效 ${preview.missing.length}` : ''}
              {blocked ? (includeEmpty ? ' · 只选 0 个有效节点，禁止保存' : ' · 命中为 0，禁止保存') : ''}
            </span>
          ) : (
            <span style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>勾选后实时预览命中节点</span>
          )}
          <span style={{ flex: '1 1 auto' }} />
          <Button small variant="ghost" onClick={() => setAdvancedOpen((open) => !open)}>
            {advancedOpen ? '收起高级匹配' : '高级匹配'}
          </Button>
          <Button small disabled={saving || blocked} onClick={() => void save()}>
            {saving ? '保存中…' : '保存节点选择'}
          </Button>
        </div>

        {advancedOpen ? (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 7, paddingTop: 4, borderTop: '1px solid var(--border)' }}>
            <span style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>高级匹配（关键词/正则），在勾选结果之上进一步收窄</span>
            <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
              <span style={{ fontSize: 11, color: 'var(--text-muted)', flex: '0 0 64px' }}>只选</span>
              <input style={{ ...inputStyle, flex: '1 1 auto' }} placeholder="关键词，空格或逗号分隔" value={include} spellCheck={false} onChange={(event) => setInclude(event.target.value)} />
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
              <span style={{ fontSize: 11, color: 'var(--text-muted)', flex: '0 0 64px' }}>排除</span>
              <input style={{ ...inputStyle, flex: '1 1 auto' }} placeholder="例如 剩余流量 到期 官网" value={exclude} spellCheck={false} onChange={(event) => setExclude(event.target.value)} />
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
              <span style={{ fontSize: 11, color: 'var(--text-muted)', flex: '0 0 64px' }}>来源</span>
              <input style={{ ...inputStyle, flex: '1 1 auto' }} placeholder="限定参与的 Provider（可留空=全部）" value={providers} spellCheck={false} onChange={(event) => setProviders(event.target.value)} />
              <label style={{ display: 'inline-flex', alignItems: 'center', gap: 4, fontSize: 11, cursor: 'pointer' }}>
                <input type="checkbox" checked={regex} onChange={(event) => setRegex(event.target.checked)} />
                正则模式
              </label>
            </div>
          </div>
        ) : null}
      </div>
    </Section>
  )
}

/** The two reorder arrows are one style, disabled when the move is impossible. */
function arrowStyle(disabled: boolean): CSSProperties {
  return {
    padding: 0,
    border: 'none',
    background: 'transparent',
    color: disabled ? 'var(--border-strong)' : 'var(--text-muted)',
    fontSize: 8,
    lineHeight: 1.1,
    cursor: disabled ? 'default' : 'pointer',
  }
}

const iconButtonStyle: CSSProperties = {
  border: 'none',
  background: 'transparent',
  color: 'var(--text-faint)',
  cursor: 'pointer',
  fontSize: 13,
  lineHeight: 1,
  padding: 0,
}
