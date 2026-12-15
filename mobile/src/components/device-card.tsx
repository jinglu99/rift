import { StyleSheet, Text, View } from 'react-native';

import {
  agentLabel,
  agentStatus,
  deviceSubtitle,
  meters,
  pathBadge,
} from '@shared/devices';
import type { Device } from '@shared/types';
import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export function DeviceCard({ d, now }: { d: Device; now: Date }) {
  const c = usePalette();
  const name = d.info.name || d.info.device_id;
  const badge = !d.local && d.online ? pathBadge(d.path) : '';
  return (
    <View
      accessibilityLabel={name}
      style={[
        styles.card,
        d.online
          ? { backgroundColor: c.surface, borderColor: c.separator }
          : { borderColor: c.borderStrong, borderStyle: 'dashed' },
      ]}
    >
      <View style={styles.head}>
        <Text style={[styles.name, { color: c.text }]}>{name}</Text>
        <View
          style={[
            styles.dot,
            {
              backgroundColor: d.online ? colors.status.done : c.borderStrong,
            },
          ]}
        />
        {badge ? (
          <View style={[styles.badge, { backgroundColor: c.fill }]}>
            <Text style={[styles.badgeText, { color: c.textSecondary }]}>
              {badge}
            </Text>
          </View>
        ) : null}
      </View>
      <Text style={[styles.sub, { color: c.textTertiary }]}>
        {deviceSubtitle(d, now)}
      </Text>
      {d.online && (
        <>
          <View style={styles.meters}>
            {meters(d).map((m) => (
              <View key={m.label} style={styles.meter}>
                <View style={styles.meterLabel}>
                  <Text style={[styles.caption, { color: c.textTertiary }]}>
                    {m.label}
                  </Text>
                  <Text style={[styles.value, { color: c.textSecondary }]}>
                    {m.value}
                  </Text>
                </View>
                <View style={[styles.bar, { backgroundColor: c.fill }]}>
                  <View
                    style={{
                      width: `${m.percent}%`,
                      height: '100%',
                      borderRadius: 2,
                      backgroundColor: m.hot
                        ? colors.status.attention
                        : c.textTertiary,
                    }}
                  />
                </View>
              </View>
            ))}
          </View>
          {(d.info.agents ?? []).length > 0 && (
            <View style={[styles.agents, { borderTopColor: c.separator }]}>
              {(d.info.agents ?? []).map((a) => {
                const st = agentStatus(a);
                return (
                  <View key={a.kind} style={styles.agent}>
                    <Text style={[styles.footnote, { color: c.text }]}>
                      {agentLabel(a)}
                    </Text>
                    {a.version ? (
                      <Text style={[styles.version, { color: c.textTertiary }]}>
                        {a.version}
                      </Text>
                    ) : null}
                    <Text
                      style={[
                        styles.footnote,
                        styles.status,
                        st.warn
                          ? {
                              color: colors.status.attention,
                              fontWeight: '500',
                            }
                          : { color: c.textTertiary },
                      ]}
                    >
                      {st.text}
                    </Text>
                  </View>
                );
              })}
            </View>
          )}
        </>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  card: {
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: radius.container,
    paddingVertical: space.md,
    paddingHorizontal: space.lg,
    marginTop: space.md,
  },
  head: { flexDirection: 'row', alignItems: 'center', gap: space.sm },
  name: { fontSize: 16, lineHeight: 22, fontWeight: '600' },
  dot: { width: 6, height: 6, borderRadius: 3 },
  badge: {
    paddingHorizontal: space.sm,
    paddingVertical: 1,
    borderRadius: radius.pill,
  },
  badgeText: { fontSize: 11, lineHeight: 16, fontWeight: '500' },
  sub: { fontSize: 12, lineHeight: 16, marginTop: 2 },
  meters: { flexDirection: 'row', gap: space.md, marginTop: space.md },
  meter: { flex: 1 },
  meterLabel: { flexDirection: 'row', justifyContent: 'space-between' },
  caption: { fontSize: 12, lineHeight: 16 },
  value: { fontSize: 12, lineHeight: 16, fontWeight: '500' },
  bar: { height: 4, borderRadius: 2, marginTop: space.xs, overflow: 'hidden' },
  agents: {
    marginTop: space.md,
    paddingTop: space.sm,
    borderTopWidth: StyleSheet.hairlineWidth,
  },
  agent: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    height: 30,
  },
  footnote: { fontSize: 13, lineHeight: 18 },
  version: { fontSize: 12, lineHeight: 16, fontFamily: 'monospace' },
  status: { marginLeft: 'auto' },
});
