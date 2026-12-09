/**
 * Raycast-inspired global Command Palette (Ctrl+K).
 *
 * Zero 1Hz tick subscriptions: reads only snapshot state and executes
 * node switching, takeover/TUN/mode toggles, inline host routing tests,
 * terminal proxy copy, and navigation from anywhere in the app.
 */

import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import {
  Activity,
  Cloud,
  Compass,
  Eraser,
  Globe,
  Layers,
  LayoutDashboard,
  Monitor,
  Moon,
  Power,
  RefreshCw,
  Search,
  Settings,
  Shield,
  Sun,
  Terminal,
  Trash2,
  Waypoints,
  Zap,
} from 'lucide-react'
import { api } from '../api/client'
import type { Action, RuleTestResult } from '../api/types'
import { useSnapshotStore, useUIStore } from '../store/stores'
import { cleanNodeDisplayName, countryName, RegionFlag, resolveCountryCode } from './RegionFlag'
import { DelayBadge, Pill } from './primitives'

interface PaletteItem {
  id: string
  group: string
  title: string
  subtitle?: string
  icon: ReactNode
  trailing?: ReactNode
  run: () => Promise<void> | void
}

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

export function CommandPalette() {
  const open = useUIStore((state) => state.commandOpen)
  const setOpen = useUIStore((state) => state.setCommandOpen)
  const setTab = useUIStore((state) => state.setTab)
  const setFocusRouteId = useUIStore((state) => state.setFocusRouteId)
  const setThemePreference = useUIStore((state) => state.setThemePreference)
  const showToast = useUIStore((state) => state.showToast)

  const snapshot = useSnapshotStore((state) => state.snapshot)

  const [query, setQuery] = useState('')
  const [activeIndex, setActiveIndex] = useState(0)
  const [testResult, setTestResult] = useState<RuleTestResult | null>(null)
  const [testing, setTesting] = useState(false)
  const [executing, setExecuting] = useState(false)

  const inputRef = useRef<HTMLInputElement>(null)
  const listRef = useRef<HTMLDivElement>(null)
  const testSeqRef = useRef(0)
  const pointerMovedRef = useRef(false)

  useEffect(() => {
    setExecuting(false)
    if (!open) return
    setQuery('')
    setActiveIndex(0)
    setTestResult(null)
    const id = window.setTimeout(() => inputRef.current?.focus(), 10)
    return () => window.clearTimeout(id)
  }, [open])

  const trimmed = query.trim()
  const looksLikeHost = trimmed.length >= 3 && trimmed.includes('.') && !/\s/.test(trimmed)

  const items = useMemo<PaletteItem[]>(() => {
    if (!snapshot) return []
    const needle = trimmed.toLowerCase()
    const list: PaletteItem[] = []

    const copyProxy = async (shell: 'ps' | 'bash' | 'cmd') => {
      const port = snapshot.takeover.mixedPort
      const text =
        shell === 'ps'
          ? `$env:HTTP_PROXY="http://127.0.0.1:${port}"; $env:HTTPS_PROXY="http://127.0.0.1:${port}"; $env:ALL_PROXY="socks5://127.0.0.1:${port}"`
          : shell === 'bash'
            ? `export http_proxy=http://127.0.0.1:${port} https_proxy=http://127.0.0.1:${port} all_proxy=socks5://127.0.0.1:${port}`
            : `set http_proxy=http://127.0.0.1:${port} && set https_proxy=http://127.0.0.1:${port}`
      try {
        await navigator.clipboard.writeText(text)
        showToast('ok', `已复制 ${shell === 'ps' ? 'PowerShell' : shell === 'bash' ? 'Bash/Zsh' : 'CMD'} 代理命令`)
      } catch {
        showToast('error', '复制失败')
      }
    }

    if (looksLikeHost) {
      list.push({
        id: 'test-host',
        group: '分流诊断',
        title: `测试 ${trimmed} 的分流归属`,
        subtitle: '按当前规则优先级树即时模拟命中路由',
        icon: <Compass size={15} style={{ color: 'var(--accent)' }} />,
        trailing: <span className="v-kbd">Enter</span>,
        run: async () => {
          const seq = ++testSeqRef.current
          setTesting(true)
          try {
            const res = await api.testAddress(trimmed)
            if (seq === testSeqRef.current) setTestResult(res)
          } catch (error) {
            if (seq === testSeqRef.current) {
              showToast('error', error instanceof Error ? error.message : '测试失败')
            }
          } finally {
            if (seq === testSeqRef.current) setTesting(false)
          }
        },
      })
    }

    const actions: PaletteItem[] = [
      {
        id: 'toggle-takeover',
        group: '全局控制',
        title: snapshot.takeover.enabled ? '停止流量接管' : '开启流量接管',
        subtitle: `当前方式：${snapshot.takeover.method === 'tun' ? 'TUN 虚拟网卡' : '系统代理'} · :${snapshot.takeover.mixedPort}`,
        icon: <Power size={15} style={{ color: snapshot.takeover.enabled ? 'var(--ok)' : 'var(--text-muted)' }} />,
        run: async () => {
          await api.setTakeover(!snapshot.takeover.enabled, snapshot.takeover.method)
          showToast('ok', snapshot.takeover.enabled ? '已停止流量接管' : '已开启流量接管')
          setOpen(false)
        },
      },
      {
        id: 'switch-method',
        group: '全局控制',
        title: snapshot.takeover.method === 'tun' ? '切换为系统代理' : '切换为 TUN 虚拟网卡',
        subtitle: '改变流量接管通道（系统代理 / TUN）',
        icon: <Shield size={15} />,
        run: async () => {
          const next = snapshot.takeover.method === 'tun' ? 'system-proxy' : 'tun'
          await api.setTakeover(snapshot.takeover.enabled, next)
          showToast('ok', next === 'tun' ? '已切换为 TUN 虚拟网卡' : '已切换为系统代理')
          setOpen(false)
        },
      },
      {
        id: 'mode-rule',
        group: '全局控制',
        title: '代理模式：规则分流',
        icon: <Waypoints size={15} />,
        trailing: snapshot.mode === 'rule' ? <Pill colour="var(--ok)">当前</Pill> : undefined,
        run: async () => {
          await api.setMode('rule')
          setOpen(false)
        },
      },
      {
        id: 'mode-global',
        group: '全局控制',
        title: '代理模式：全局代理',
        icon: <Waypoints size={15} />,
        trailing: snapshot.mode === 'global' ? <Pill colour="var(--ok)">当前</Pill> : undefined,
        run: async () => {
          await api.setMode('global')
          setOpen(false)
        },
      },
      {
        id: 'mode-direct',
        group: '全局控制',
        title: '代理模式：全局直连',
        icon: <Waypoints size={15} />,
        trailing: snapshot.mode === 'direct' ? <Pill colour="var(--ok)">当前</Pill> : undefined,
        run: async () => {
          await api.setMode('direct')
          setOpen(false)
        },
      },
      {
        id: 'probe-all',
        group: '全局控制',
        title: '全部代理路由组立即测速',
        icon: <Zap size={15} />,
        run: async () => {
          setOpen(false)
          void api
            .probeSpeed()
            .then(() => showToast('ok', '全部路由组测速完成'))
            .catch((error) => showToast('error', error instanceof Error ? error.message : '测速失败'))
        },
      },
      {
        id: 'flush-cache',
        group: '全局控制',
        title: '清理 DNS 与 FakeIP 缓存',
        subtitle: '清空域名解析与 FakeIP 映射，不强断现有连接',
        icon: <RefreshCw size={15} />,
        run: async () => {
          setOpen(false)
          try {
            await api.flushCache()
            showToast('ok', '已清理 DNS 与 FakeIP 缓存')
          } catch (error) {
            showToast('error', error instanceof Error ? error.message : '清理缓存失败')
          }
        },
      },
      {
        id: 'update-assets',
        group: '全局控制',
        title: '更新内置规则库（.mrs / GeoIP）',
        subtitle: '从 MetaCubeX 官方仓库检查并增量刷新规则集',
        icon: <RefreshCw size={15} />,
        run: async () => {
          setOpen(false)
          showToast('ok', '正在后台检查规则库更新…')
          void api
            .updateRuleAssets()
            .then((res) => {
              if (res.updated > 0) showToast('ok', `规则库已更新 ${res.updated} 项`)
              else if (res.failed > 0) showToast('error', `规则库部分更新失败：${res.error || res.failed}`)
              else showToast('ok', '内置规则库已是最新')
            })
            .catch((error) => showToast('error', error instanceof Error ? error.message : '更新规则库失败'))
        },
      },
      {
        id: 'refresh-providers',
        group: '全局控制',
        title: '刷新全部已启用的订阅源',
        icon: <RefreshCw size={15} />,
        run: async () => {
          setOpen(false)
          const enabled = snapshot.providers.filter((p) => p.enabled)
          if (enabled.length === 0) {
            showToast('error', '没有已启用的订阅源')
            return
          }
          void (async () => {
            let failures = 0
            for (const p of enabled) {
              try {
                await api.refreshProvider(p.id)
              } catch {
                failures += 1
              }
            }
            if (failures === 0) showToast('ok', `已刷新 ${enabled.length} 个订阅源`)
            else showToast('error', `已刷新 ${enabled.length - failures} 个，${failures} 个失败`)
          })()
        },
      },
      {
        id: 'copy-ps',
        group: '终端代理',
        title: '复制 PowerShell 代理命令',
        subtitle: `$env:HTTP_PROXY="http://127.0.0.1:${snapshot.takeover.mixedPort}"`,
        icon: <Terminal size={15} />,
        run: async () => {
          await copyProxy('ps')
          setOpen(false)
        },
      },
      {
        id: 'copy-bash',
        group: '终端代理',
        title: '复制 Bash / Zsh 代理命令',
        subtitle: `export http_proxy=http://127.0.0.1:${snapshot.takeover.mixedPort}`,
        icon: <Terminal size={15} />,
        run: async () => {
          await copyProxy('bash')
          setOpen(false)
        },
      },
      {
        id: 'copy-cmd',
        group: '终端代理',
        title: '复制 CMD 代理命令',
        subtitle: `set http_proxy=http://127.0.0.1:${snapshot.takeover.mixedPort}`,
        icon: <Terminal size={15} />,
        run: async () => {
          const p = snapshot.takeover.mixedPort
          await navigator.clipboard.writeText(`set http_proxy=http://127.0.0.1:${p} && set https_proxy=http://127.0.0.1:${p}`)
          showToast('ok', '已复制 CMD 代理命令')
          setOpen(false)
        },
      },
      {
        id: 'flush-cache',
        group: '快捷操作',
        title: '清理 DNS 与 Fake-IP 缓存',
        subtitle: '域名解析异常时立即刷新缓存',
        icon: <Eraser size={15} />,
        run: async () => {
          await api.flushCache()
          showToast('ok', '已清理 DNS / Fake-IP 缓存')
          setOpen(false)
        },
      },
      {
        id: 'close-all-conns',
        group: '快捷操作',
        title: '断开全部活动连接',
        subtitle: '切换节点或规则后立即重置现有长连接',
        icon: <Trash2 size={15} />,
        run: async () => {
          await api.closeAllConnections()
          showToast('ok', '已断开全部活动连接')
          setOpen(false)
        },
      },
      {
        id: 'theme-system',
        group: '外观与导航',
        title: '外观：跟随系统主题',
        icon: <Monitor size={15} />,
        run: async () => {
          setThemePreference('system')
          await api.patchLocal({ themeOverride: 'system' }).catch(() => {})
          setOpen(false)
        },
      },
      {
        id: 'theme-dark',
        group: '外观与导航',
        title: '外观：切换深色模式',
        icon: <Moon size={15} />,
        run: async () => {
          setThemePreference('dark')
          await api.patchLocal({ themeOverride: 'dark' }).catch(() => {})
          setOpen(false)
        },
      },
      {
        id: 'theme-light',
        group: '外观与导航',
        title: '外观：切换浅色模式',
        icon: <Sun size={15} />,
        run: async () => {
          setThemePreference('light')
          await api.patchLocal({ themeOverride: 'light' }).catch(() => {})
          setOpen(false)
        },
      },
      {
        id: 'nav-dashboard',
        group: '外观与导航',
        title: '前往：仪表盘',
        icon: <LayoutDashboard size={15} />,
        run: () => {
          setTab('dashboard')
          setOpen(false)
        },
      },
      {
        id: 'nav-proxies',
        group: '外观与导航',
        title: '前往：节点选择',
        icon: <Globe size={15} />,
        run: () => {
          setTab('proxies')
          setOpen(false)
        },
      },
      {
        id: 'nav-routes',
        group: '外观与导航',
        title: '前往：路由规则',
        icon: <Waypoints size={15} />,
        run: () => {
          setTab('routes')
          setOpen(false)
        },
      },
      {
        id: 'nav-providers',
        group: '外观与导航',
        title: '前往：订阅源',
        icon: <Layers size={15} />,
        run: () => {
          setTab('providers')
          setOpen(false)
        },
      },
      {
        id: 'nav-activity',
        group: '外观与导航',
        title: '前往：活动连接与日志',
        icon: <Activity size={15} />,
        run: () => {
          setTab('activity')
          setOpen(false)
        },
      },
      {
        id: 'nav-settings',
        group: '外观与导航',
        title: '前往：设置',
        icon: <Settings size={15} />,
        run: () => {
          setTab('settings')
          setOpen(false)
        },
      },
      {
        id: 'nav-settings-sync',
        group: '外观与导航',
        title: '前往：WebDAV 云同步设置',
        subtitle: '云端备份与差异对比恢复',
        icon: <Cloud size={15} />,
        run: () => {
          useUIStore.getState().openSettingsCategory('sync')
          setOpen(false)
        },
      },
      {
        id: 'nav-settings-network',
        group: '外观与导航',
        title: '前往：网络、TUN 服务与本机网络',
        icon: <Shield size={15} />,
        run: () => {
          useUIStore.getState().openSettingsCategory('network')
          setOpen(false)
        },
      },
    ]

    const tokens = needle ? needle.split(/\s+/).filter(Boolean) : []
    const matchesTokens = (haystack: string) => {
      if (tokens.length === 0) return true
      const lower = haystack.toLowerCase()
      return tokens.every((tok) => lower.includes(tok))
    }

    for (const act of actions) {
      if (matchesTokens(`${act.title} ${act.subtitle ?? ''} ${act.group} ${act.id}`)) {
        list.push(act)
      }
    }

    // Cross-group node search (supports Chinese region names like 日本 / 新加坡 / 美国)
    const proxyRoutes = snapshot.routes.filter((r) => r.action === 'proxy')
    let nodeCount = 0
    for (const route of proxyRoutes) {
      for (const node of route.nodes) {
        if (nodeCount >= 24) break
        const clean = cleanNodeDisplayName(node.name)
        const code = resolveCountryCode(node)
        const regionZh = code ? countryName(code) : ''
        const haystack = `${node.name} ${clean} ${route.name} ${node.exitCountry ?? ''} ${code} ${regionZh}`
        if (!matchesTokens(haystack)) continue
        if (!needle && nodeCount >= 6) break

        nodeCount += 1
        const selected = route.currentNode === node.name || node.selected
        list.push({
          id: `node:${route.id}:${node.name}`,
          group: '切换节点',
          title: clean,
          subtitle: `${route.name}${regionZh ? ` · ${regionZh}` : ''}${selected ? ' · 当前使用中' : ''}`,
          icon: <RegionFlag code={code} size={17} />,
          trailing: (
            <DelayBadge
              delay={node.delay}
              failed={node.failed}
              refused={node.refused}
              httpStatus={node.httpStatus}
            />
          ),
          run: async () => {
            await api.selectNode(route.id, node.name)
            showToast('ok', `${route.name} 已切换至 ${clean}`)
            setOpen(false)
          },
        })
      }
    }

    return list
  }, [snapshot, trimmed, looksLikeHost, setOpen, setTab, setFocusRouteId, setThemePreference, showToast])

  const safeIndex = Math.min(activeIndex, Math.max(0, items.length - 1))

  const executeItem = async (item: PaletteItem) => {
    if (executing) return
    setExecuting(true)
    try {
      await item.run()
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '执行命令失败')
    } finally {
      setExecuting(false)
    }
  }

  useEffect(() => {
    if (!open) return
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.preventDefault()
        event.stopPropagation()
        event.stopImmediatePropagation()
        setOpen(false)
      } else if (event.key === 'ArrowDown') {
        event.preventDefault()
        pointerMovedRef.current = false
        setActiveIndex((idx) => (items.length > 0 ? (idx + 1) % items.length : 0))
      } else if (event.key === 'ArrowUp') {
        event.preventDefault()
        pointerMovedRef.current = false
        setActiveIndex((idx) => (items.length > 0 ? (idx - 1 + items.length) % items.length : 0))
      } else if (event.key === 'Enter') {
        const current = items[safeIndex]
        if (current) {
          event.preventDefault()
          void executeItem(current)
        }
      }
    }
    window.addEventListener('keydown', onKey, true)
    return () => window.removeEventListener('keydown', onKey, true)
  }, [open, items, safeIndex, setOpen, executing])

  useEffect(() => {
    const activeEl = listRef.current?.querySelector<HTMLElement>(`[data-cmd-idx="${safeIndex}"]`)
    activeEl?.scrollIntoView({ block: 'nearest' })
  }, [safeIndex])

  if (!open) return null

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="全局命令面板"
      style={{
        position: 'fixed',
        inset: 0,
        zIndex: 85,
        display: 'flex',
        alignItems: 'flex-start',
        justifyContent: 'center',
        paddingTop: 72,
      }}
    >
      <div
        className="v-drawer-backdrop"
        onClick={() => setOpen(false)}
        style={{ position: 'absolute', inset: 0 }}
        aria-hidden
      />
      <div className="v-cmd-panel" style={{ position: 'relative' }}>
        {/* Search Input Row */}
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            gap: 10,
            padding: '12px 16px',
            borderBottom: '1px solid var(--border)',
          }}
        >
          <Search size={16} style={{ color: 'var(--accent)', flex: 'none' }} />
          <input
            ref={inputRef}
            type="text"
            value={query}
            spellCheck={false}
            onChange={(event) => {
              setQuery(event.target.value)
              setActiveIndex(0)
              setTestResult(null)
            }}
            placeholder="搜索节点、切换 TUN/模式、复制终端代理，或输入域名诊断归属…"
            style={{
              flex: 1,
              border: 'none',
              outline: 'none',
              background: 'transparent',
              color: 'var(--text)',
              fontSize: 13.5,
            }}
          />
          <span className="v-kbd">Esc</span>
        </div>

        {/* Inline Rule Test Result Card */}
        {testResult ? (
          <div
            style={{
              padding: '10px 16px',
              borderBottom: '1px solid var(--border)',
              background: 'color-mix(in srgb, var(--accent) 8%, var(--surface))',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: 10,
              flexWrap: 'wrap',
              fontSize: 12,
            }}
          >
            <div style={{ display: 'flex', alignItems: 'center', gap: 7, flexWrap: 'wrap' }}>
              <span className="mono selectable" style={{ fontWeight: 650 }}>
                {testResult.host}
              </span>
              <span style={{ color: 'var(--text-faint)' }}>→</span>
              {testResult.matched ? (
                <Pill title={testResult.matched.source}>{testResult.matched.rule}</Pill>
              ) : (
                <Pill colour="var(--warn)">未命中显式规则</Pill>
              )}
              <Pill colour={ACTION_COLOUR[testResult.action]}>{ACTION_LABEL[testResult.action]}</Pill>
              {testResult.groupName ? <span style={{ fontWeight: 600 }}>{testResult.groupName}</span> : null}
              {testResult.outbound ? (
                <span className="mono selectable" style={{ color: 'var(--text-muted)', fontSize: 11.5 }}>
                  ({testResult.outbound})
                </span>
              ) : null}
            </div>
            {testResult.note ? (
              <span style={{ fontSize: 11, color: 'var(--text-faint)' }}>{testResult.note}</span>
            ) : null}
          </div>
        ) : null}

        {/* Command & Node Results */}
        <div ref={listRef} style={{ flex: '1 1 auto', minHeight: 0, overflowY: 'auto', padding: 8 }}>
          {items.length === 0 ? (
            <div style={{ padding: '28px 16px', textAlign: 'center', fontSize: 12.5, color: 'var(--text-faint)' }}>
              {testing ? '正在诊断…' : '没有匹配的命令或节点'}
            </div>
          ) : (
            items.map((item, idx) => {
              const active = idx === safeIndex
              const prevGroup = idx > 0 ? items[idx - 1]!.group : null
              const showGroup = item.group !== prevGroup
              return (
                <div key={item.id}>
                  {showGroup ? (
                    <div
                      style={{
                        padding: '6px 10px 3px',
                        fontSize: 10.5,
                        fontWeight: 600,
                        color: 'var(--text-faint)',
                        letterSpacing: '0.03em',
                      }}
                    >
                      {item.group}
                    </div>
                  ) : null}
                  <button
                    type="button"
                    data-cmd-idx={idx}
                    onMouseMove={() => {
                      pointerMovedRef.current = true
                    }}
                    onMouseEnter={() => {
                      if (pointerMovedRef.current) setActiveIndex(idx)
                    }}
                    onClick={() => void executeItem(item)}
                    className={`v-cmd-item ${active ? 'v-cmd-item-active' : ''}`}
                  >
                    <div style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0, flex: 1 }}>
                      <span style={{ display: 'inline-flex', alignItems: 'center', flex: 'none', color: 'var(--text-muted)' }}>
                        {item.icon}
                      </span>
                      <div style={{ display: 'flex', flexDirection: 'column', gap: 1, minWidth: 0 }}>
                        <span style={{ fontWeight: 550, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                          {item.title}
                        </span>
                        {item.subtitle ? (
                          <span style={{ fontSize: 11, color: 'var(--text-faint)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                            {item.subtitle}
                          </span>
                        ) : null}
                      </div>
                    </div>
                    {item.trailing ? <div style={{ flex: 'none' }}>{item.trailing}</div> : null}
                  </button>
                </div>
              )
            })
          )}
        </div>
      </div>
    </div>
  )
}
