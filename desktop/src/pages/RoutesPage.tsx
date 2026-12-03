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

import { useMemo, useState, type CSSProperties } from 'react'
import type { Action, Policy, RuleTestResult, RouteView } from '../api/types'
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
