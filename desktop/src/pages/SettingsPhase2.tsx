/**
 * The Phase 2A status cards: the elevated service, the machine's own network, and UWP
 * loopback.
 *
 * They are separate from the settings form because they are read-mostly: the numbers come
 * from the snapshot, refreshed by the core on a timer, and the only actions are explicit
 * ones that change the machine. Keeping them here rather than inline in the page is also
 * what keeps the settings form from re-rendering when a peer count changes.
 */

import { useState } from 'react'
import { api } from '../api/client'
import { useSnapshotStore, useUIStore } from '../store/stores'
import { Button, Pill, Section } from '../components/primitives'

export function Phase2Cards() {
  const service = useSnapshotStore((state) => state.snapshot?.service)
  const devnet = useSnapshotStore((state) => state.snapshot?.devnet)
  const uwp = useSnapshotStore((state) => state.snapshot?.uwpLoopback)
  const noSystemProxy = useSnapshotStore((state) => state.snapshot?.takeover.noSystemProxy ?? false)
  const showToast = useUIStore((state) => state.showToast)

  const [refreshing, setRefreshing] = useState(false)
  const [exempting, setExempting] = useState(false)

  const refresh = async () => {
    setRefreshing(true)
    try {
      await api.refreshDevNet()
      showToast('ok', '已重新读取本机网络')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '刷新失败')
    } finally {
      setRefreshing(false)
    }
  }

  const exempt = async () => {
    setExempting(true)
    try {
      const result = await api.exemptUWPLoopback()
      // Zero is a normal answer, not a failure: it means the machine was already in the
      // state the button asks for.
      showToast('ok', result.added ? `已豁免 ${result.added} 个应用容器` : '全部应用容器都已豁免')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '豁免失败')
    } finally {
      setExempting(false)
    }
  }

  return (
    <>
      <Section
        title="TUN 服务"
        right={
          service?.pipeReady ? (
            <Pill colour="var(--ok)">管道就绪</Pill>
          ) : service?.installed ? (
            <Pill colour="var(--warn)">已安装 · 未运行</Pill>
          ) : (
            <Pill colour="var(--text-faint)">未安装</Pill>
          )
        }
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 4, fontSize: 11.5 }}>
          <span style={{ color: 'var(--text-muted)' }}>
            {service?.pipeReady
              ? 'TUN 模式由这个服务运行，因此切换不需要每次弹管理员授权。'
              : 'TUN 模式需要管理员权限。安装一次这个服务后，开关 TUN 就不再弹授权框。'}
          </span>
          {service?.version ? (
            <span className="tnum" style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
              版本 {service.version}
            </span>
          ) : null}
          {service?.error ? (
            <span style={{ fontSize: 10.5, color: 'var(--danger)' }} className="selectable">
              {service.error}
            </span>
          ) : null}
          <span style={{ fontSize: 10, color: 'var(--text-faint)' }}>
            安装需要提权：在命令行运行 <span className="mono">vane-service.exe -install</span>。
          </span>
        </div>
      </Section>

      <Section
        title="DevNet（局域网 / Tailscale）"
        right={
          <Button small disabled={refreshing} onClick={() => void refresh()}>
            {refreshing ? '读取中…' : '刷新'}
          </Button>
        }
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 5, fontSize: 11.5 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <Pill colour={devnet?.enabled ? 'var(--ok)' : 'var(--text-faint)'}>
              {devnet?.enabled ? '保留直连' : '未启用'}
            </Pill>
            <span className="tnum" style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
              {devnet?.ruleCount ?? 0} 条直连规则 · {devnet?.lanBypassCount ?? 0} 条绕行项
            </span>
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <span style={{ fontSize: 10.5, color: 'var(--text-muted)' }}>Tailscale</span>
            {devnet?.tailscaleRunning ? (
              <>
                <Pill colour="var(--ok)">运行中</Pill>
                <span className="tnum" style={{ fontSize: 10.5, color: 'var(--text-faint)' }}>
                  {devnet.tailscaleSuffix ?? '无 MagicDNS'} · {devnet.peerCount} 个节点
                </span>
              </>
            ) : (
              <Pill colour="var(--text-faint)">未运行</Pill>
            )}
          </div>
          <span style={{ fontSize: 10, color: 'var(--text-faint)', lineHeight: 1.55 }}>
            局域网与 tailnet 会被编译成直连规则并排除出 TUN，否则打印机与 SSH 会话会一起被
            送进隧道。读取使用 <span className="mono">tailscale status --json</span>，
            缺失时按「没有 tailnet」处理。
          </span>
        </div>
      </Section>

      <Section
        title="UWP 回环豁免"
        right={
          <Button
            small
            disabled={exempting || noSystemProxy || !uwp?.supported || (uwp?.exempted ?? 0) >= (uwp?.total ?? 0)}
            title={
              noSystemProxy
                ? '安全调试模式下禁止修改整机级安全设置'
                : !uwp?.supported
                  ? '此平台没有 UWP 应用容器'
                  : undefined
            }
            onClick={() => void exempt()}
          >
            {exempting ? '处理中…' : '豁免全部'}
          </Button>
        }
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 4, fontSize: 11.5 }}>
          <div style={{ display: 'flex', alignItems: 'baseline', gap: 6 }}>
            <span className="tnum" style={{ fontSize: 14, fontWeight: 600 }}>
              {uwp?.exempted ?? 0}
            </span>
            <span className="tnum" style={{ fontSize: 11, color: 'var(--text-faint)' }}>
              / {uwp?.total ?? 0}
            </span>
            <span style={{ fontSize: 10.5, color: 'var(--text-muted)' }}>个应用容器已豁免</span>
          </div>
          <span style={{ fontSize: 10, color: 'var(--text-faint)', lineHeight: 1.55 }}>
            UWP 应用默认无法连接本地回环，因此也连不上本地代理端口。豁免是整机级设置，需要
            提权；安全调试模式下按钮会被禁用，而不是弹出一个注定失败的授权框。
          </span>
          {uwp?.error ? (
            <span style={{ fontSize: 10.5, color: 'var(--danger)' }} className="selectable">
              {uwp.error}
            </span>
          ) : null}
        </div>
      </Section>
    </>
  )
}
