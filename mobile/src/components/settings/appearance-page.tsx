import { presets } from '@shared/palette';
import { categoryDesc } from '@shared/settingsnav';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { Icon } from '@/components/icon';
import { Group, Note, SettingPage } from '@/components/setting-page';
import { TextButton } from '@/components/text-button';
import { Markdown } from '@/markdown/markdown';
import { defaultLook, setLook, SIZE, useLook, useSized } from '@/theme/look';
import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export function AppearancePage() {
  const c = usePalette();
  const look = useLook();
  const sized = useSized();
  const same =
    look.size === defaultLook.size && look.light === '' && look.dark === '';
  const step = (by: number, label: string, icon: 'plus' | 'minus') => {
    const off = look.size + by < SIZE.min || look.size + by > SIZE.max;
    return (
      <Pressable
        accessibilityRole="button"
        accessibilityLabel={label}
        accessibilityState={{ disabled: off }}
        disabled={off}
        onPress={() => setLook({ size: look.size + by })}
        style={({ pressed }) => [
          styles.step,
          { backgroundColor: c.fill, opacity: off ? 0.4 : pressed ? 0.6 : 1 },
        ]}
      >
        <Icon name={icon} size={18} color={c.text} />
      </Pressable>
    );
  };
  return (
    <SettingPage
      title="界面"
      right={
        !same && (
          <TextButton
            label="恢复默认"
            quiet
            onPress={() => setLook(defaultLook)}
          />
        )
      }
    >
      <Note>{categoryDesc('appearance', 'phone')}</Note>
      <View
        accessibilityLabel="预览"
        style={[styles.demo, { borderColor: c.separator }]}
      >
        <Text
          style={[
            styles.me,
            sized(16, 24),
            { backgroundColor: c.fill, color: c.text },
          ]}
        >
          登录偶尔会失败，查一下原因
        </Text>
        <Markdown text="判断过期时用的是本机时钟，改成留出 `30s` 余量就好了。" />
      </View>
      <Group
        title="对话字号"
        note="你和 Agent 的消息。手机系统里的字体大小也会一起生效。"
      >
        <View style={styles.steps}>
          {step(-1, '小一点', 'minus')}
          <Text
            accessibilityLabel={`字号 ${look.size}`}
            style={[styles.size, { color: c.text }]}
          >
            {look.size}
          </Text>
          {step(1, '大一点', 'plus')}
        </View>
      </Group>
      <Group title="背景颜色" note="用浅色还是深色跟随手机系统。">
        {(
          [
            ['light', '浅色模式'],
            ['dark', '深色模式'],
          ] as const
        ).map(([mode, label]) => (
          <View key={mode} style={styles.mode}>
            <Text style={[styles.name, { color: c.text }]}>{label}</Text>
            <View
              accessibilityRole="radiogroup"
              accessibilityLabel={`${label}的背景颜色`}
              style={styles.swatches}
            >
              {[['默认', ''], ...presets[mode]].map(([name, color]) => {
                const on = look[mode] === color;
                return (
                  <Pressable
                    key={name}
                    accessibilityRole="radio"
                    accessibilityLabel={`${label}，${name}`}
                    accessibilityState={{ checked: on }}
                    onPress={() => setLook({ [mode]: color })}
                    style={styles.choice}
                  >
                    <View
                      style={[
                        styles.swatch,
                        {
                          backgroundColor: color || colors[mode].bg,
                          borderColor: on ? c.text : c.separator,
                          borderWidth: on ? 2.5 : 1,
                        },
                      ]}
                    />
                    <Text
                      style={[
                        styles.under,
                        { color: on ? c.text : c.textTertiary },
                      ]}
                    >
                      {name}
                    </Text>
                  </Pressable>
                );
              })}
            </View>
          </View>
        ))}
      </Group>
    </SettingPage>
  );
}

const styles = StyleSheet.create({
  demo: {
    gap: space.md,
    marginTop: space.lg,
    padding: space.lg,
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: radius.card,
  },
  me: {
    alignSelf: 'flex-end',
    maxWidth: '84%',
    borderRadius: 20,
    borderBottomRightRadius: 6,
    paddingVertical: space.md,
    paddingHorizontal: space.lg,
    overflow: 'hidden',
  },
  steps: { flexDirection: 'row', alignItems: 'center', gap: space.md },
  step: {
    width: 48,
    height: 44,
    borderRadius: radius.control,
    alignItems: 'center',
    justifyContent: 'center',
  },
  size: {
    minWidth: 36,
    fontSize: 18,
    lineHeight: 25,
    fontWeight: '600',
    textAlign: 'center',
  },
  mode: { gap: space.sm, paddingVertical: space.sm },
  name: { fontSize: 16, lineHeight: 22 },
  swatches: { flexDirection: 'row', flexWrap: 'wrap', gap: space.md },
  choice: { alignItems: 'center', gap: space.xs, minWidth: 46 },
  swatch: { width: 40, height: 40, borderRadius: radius.pill },
  under: { fontSize: 12, lineHeight: 17 },
});
