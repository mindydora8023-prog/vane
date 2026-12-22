import React, { useMemo } from 'react';
import { backend } from '../bridge';
import { RuleTableView, type RuleTableTargetOption, type RuleTableTransport } from './RuleTableView';
import type { SnapshotView } from '../types';
import { humanizeOutboundName } from '../utils/format';
import '../rule-table/rule-table-host.css';

export interface RuleTablePanelProps {
  snapshot?: SnapshotView;
  connected: boolean;
  onToast: (text: string, isError?: boolean) => void;
  onSnapshot: (snap: SnapshotView) => void;
}

/**
 * Desktop adapter for the shared rule-table frontend. The component, layout,
 * interactions and pagination are imported unchanged by the Android WebView
 * entry; this file only maps Wails backend calls to the common transport.
 */
export const RuleTablePanel: React.FC<RuleTablePanelProps> = ({ snapshot, connected, onToast, onSnapshot }) => {
  const transport = useMemo<RuleTableTransport>(
    () => ({
      page: (query, target, offset, limit) => backend.ruleTable(query, target, offset, limit),
      add: async (value, to) => {
        const updated = await backend.addRule(value, to);
        onSnapshot(updated);
        return updated;
      },
      remove: async (index, value) => {
        const updated = await backend.removeRule(index, value);
        onSnapshot(updated);
        return updated;
      },
      setTarget: async (index, to) => {
        const updated = await backend.setRuleTarget(index, to);
        onSnapshot(updated);
        return updated;
      },
      move: async (index, delta) => {
        const updated = await backend.moveRule(index, delta);
        onSnapshot(updated);
        return updated;
      },
    }),
    [onSnapshot],
  );

  const targets = useMemo<RuleTableTargetOption[]>(() => {
    const ids = ['block', 'proxy', 'direct'];
    for (const g of snapshot?.groups ?? []) ids.push(g.id);
    for (const n of snapshot?.nodes ?? []) ids.push(n.tag);
    return Array.from(new Set(ids.filter(Boolean))).map((id) => ({
      id,
      label: humanizeOutboundName(snapshot, id),
    }));
  }, [snapshot]);

  return (
    <div className="v-rule-host">
      <RuleTableView
        transport={transport}
        targets={targets}
        summary={snapshot?.ruleTable}
        connected={connected}
        onToast={onToast}
      />
    </div>
  );
};
