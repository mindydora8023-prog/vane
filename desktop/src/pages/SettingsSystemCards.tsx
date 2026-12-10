/**
 * Network & Windows System Services grouped settings:
 * TUN service, DevNet LAN/Tailscale bypass, and UWP loopback exemption.
 */

import { useState } from 'react'
import { Copy, RefreshCw, Terminal } from 'lucide-react'
import { api } from '../api/client'
import { useSnapshotStore, useUIStore } from '../store/stores'
import { Button, Pill, SettingGroup, SettingRow, quotaPercent } from '../components/primitives'

export function Phase2Cards() {
  const service = useSnapshotStore((state) => state.snapshot?.service)
  const devnet = useSnapshotStore((state) => state.snapshot?.devnet)
  const uwp = useSnapshotStore((state) => state.snapshot?.uwpLoopback)
  const noSystemProxy = useSnapshotStore((state) => state.snapshot?.takeover.noSystemProxy ?? false)
  const showToast = useUIStore((state) => state.showToast)

  const [refreshing, setRefreshing] = useState(false)
  const [exempting, setExempting] = useState(false)
  const [showServiceCmds, setShowServiceCmds] = useState(false)

  const refresh = async () => {
    setRefreshing(true)
    try {
      await api.refreshDevNet()
      showToast('ok', '已刷新本机网络拓扑')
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
      showToast('ok', result.added ? `已豁免 ${result.added} 个应用容器` : '全部应用容器都已豁免')
    } catch (error) {
      showToast('error', error instanceof Error ? error.message : '豁免失败')
    } finally {
      setExempting(false)
    }
  }

  const copyServiceCmd = async (cmd: string, label: string) => {
    try {
      await navigator.clipboard.writeText(cmd)
      showToast('ok', `已复制${label}`)
    } catch {
      showToast('error', '复制失败')
    }
  }

  const uwpPct = quotaPercent(uwp?.exempted ?? 0, uwp?.total ?? 0)
  const uwpAllExempted = (uwp?.total ?? 0) > 0 && (uwp?.exempted ?? 0) >= (uwp?.total ?? 0)

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 20 }}>
      <SettingGroup
        title="TUN 提权服务"
        subtitle="一次安装后，开关 TUN 虚拟网卡无需每次弹管理员授权"
        right={
          service?.pipeReady ? (
            <Pill colour="var(--ok)">服务就绪</Pill>
          ) : service?.installed ? (
            <Pill colour="var(--warn)">已安装 · 未运行</Pill>
          ) : (
            <Pill colour="var(--text-faint)">未安装</Pill>
          )
        }
      >
        <SettingRow
          label="Windows 服务状态"
          badge={service?.version ? <Pill>v{service.version}</Pill> : undefined}
          hint={
            service?.error ? (
              <span className="selectable" style={{ color: 'var(--danger)' }}>
                {service.error}
              </span>
            ) : service?.pipeReady ? (
              'TUN 模式当前由该系统服务托管运行，可安全进行全局流量接管与严格出口锁定'
            ) : (
              '启用 TUN 模式需要管理员权限，使用管理员终端执行安装命令后即可免 UAC 随时切换'
            )
          }
        >
          {service?.pipeReady ? (
            <Button small variant="ghost" onClick={() => setShowServiceCmds((v) => !v)}>
              {showServiceCmds ? '收起维护命令' : '维护命令'}
            </Button>
          ) : (
            <span style={{ fontSize: 12, color: 'var(--text-muted)' }}>
              {service?.installed ? '等待启动' : '尚未安装'}
            </span>
          )}
        </SettingRow>

        {!service?.pipeReady || showServiceCmds ? (
          <SettingRow
            label={service?.pipeReady ? '卸载命令' : '安装命令'}
            hint={
              <span className="mono selectable" style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}>
                <Terminal size={11} />
                {service?.pipeReady ? 'vane-service.exe -uninstall' : 'vane-service.exe -install'}
              </span>
            }
          >
            <Button
              small
              onClick={() =>
                void copyServiceCmd(
                  service?.pipeReady ? 'vane-service.exe -uninstall' : 'vane-service.exe -install',
                  service?.pipeReady ? '服务卸载命令' : '服务安装命令',
                )
              }
            >
              <Copy size={12} />
              复制命令
            </Button>
          </SettingRow>
        ) : null}
      </SettingGroup>

      <SettingGroup
        title="本机局域网与 Tailscale（DevNet）"
        subtitle="自动排除局域网和内网覆盖网络，防止本地设备或 SSH 被送进代理隧道"
        right={
          <Button small loading={refreshing} onClick={() => void refresh()}>
            <RefreshCw size={12} />
            刷新拓扑
          </Button>
        }
      >
        <SettingRow
          label="局域网直连保护"
          hint={
            <span className="tnum">
              {devnet?.ruleCount ?? 0} 条直连规则 · {devnet?.lanBypassCount ?? 0} 条绕行网段
            </span>
          }
        >
          <Pill colour={devnet?.enabled ? 'var(--ok)' : 'var(--text-faint)'}>
            {devnet?.enabled ? '已启用' : '未启用'}
          </Pill>
        </SettingRow>

        <SettingRow
          label="本机 Tailscale"
          hint={
            <span className="tnum">
              {devnet?.tailscaleRunning
                ? `${devnet.tailscaleSuffix || '无 MagicDNS'} · ${devnet.peerCount} 个节点`
                : '未检测到运行的 tailscale 客户端'}
            </span>
          }
        >
          <Pill colour={devnet?.tailscaleRunning ? 'var(--ok)' : 'var(--text-faint)'}>
            {devnet?.tailscaleRunning ? '运行中' : '未运行'}
          </Pill>
        </SettingRow>
      </SettingGroup>

      <SettingGroup
        title="Windows UWP 应用回环豁免"
        subtitle="让 Microsoft Store 应用在系统代理模式下也能连接本地代理端口"
        right={
          <Button
            small
            variant="primary"
            loading={exempting}
            disabled={noSystemProxy || !uwp?.supported || uwpAllExempted}
            title={
              noSystemProxy
                ? '安全调试模式下禁止修改整机级安全设置'
                : !uwp?.supported
                  ? '当前系统不支持 UWP 应用容器'
                  : uwpAllExempted
                    ? '当前所有已安装的 UWP 应用容器均已豁免'
                    : undefined
            }
            onClick={() => void exempt()}
          >
            {uwpAllExempted ? '已全部豁免' : '豁免全部容器'}
          </Button>
        }
      >
        <div style={{ padding: '12px 16px', display: 'flex', flexDirection: 'column', gap: 8 }}>
          <div style={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between' }}>
            <div style={{ display: 'flex', alignItems: 'baseline', gap: 6 }}>
              <span className="tnum" style={{ fontSize: 18, fontWeight: 700 }}>
                {uwp?.exempted ?? 0}
              </span>
              <span className="tnum" style={{ fontSize: 12, color: 'var(--text-faint)' }}>
                / {uwp?.total ?? 0} 个应用容器已豁免
              </span>
            </div>
            <span className="tnum" style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>
              {uwpPct}%
            </span>
          </div>
          <div style={{ height: 5, borderRadius: 999, background: 'var(--surface-raised)', overflow: 'hidden' }}>
            <div style={{ width: `${uwpPct}%`, height: '100%', background: 'var(--ok)', borderRadius: 999 }} />
          </div>
          {uwp?.error ? (
            <span className="selectable" style={{ fontSize: 11.5, color: 'var(--danger)' }}>
              {uwp.error}
            </span>
          ) : null}
        </div>
      </SettingGroup>
    </div>
  )
}
