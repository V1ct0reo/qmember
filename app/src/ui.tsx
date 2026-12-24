// The shared controls of the design (ADR 0025). 4-point grid, targets of at least 44.

import type { ReactNode } from 'react';
import { createContext, useCallback, useContext, useMemo, useRef, useState } from 'react';
import {
  ActivityIndicator, Animated, KeyboardAvoidingView, Modal, Pressable, ScrollView, StyleSheet, Text, TextInput, View,
  type StyleProp, type TextInputProps, type ViewStyle,
} from 'react-native';
import { GestureHandlerRootView } from 'react-native-gesture-handler';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { Icon } from './components/Icon';
import type { IconName } from './components/iconPaths';
import { C, NEUTRAL, personColour, sans, serif, type Tint } from './theme';

/* ---------- text ---------- */

export const Heading = ({ children }: { children: ReactNode }) => <Text style={styles.heading} accessibilityRole="header">{children}</Text>;
export const Body = ({ children }: { children: ReactNode }) => <Text style={styles.body}>{children}</Text>;
export const Muted = ({ children, center }: { children: ReactNode; center?: boolean }) => (
  <Text style={[styles.muted, center && { textAlign: 'center' }]}>{children}</Text>
);
export const Caption = ({ children }: { children: ReactNode }) => <Text style={styles.caption}>{children}</Text>;
export const ErrorText = ({ children }: { children: ReactNode }) => (
  <Text style={styles.error} accessibilityRole="alert">{children}</Text>
);

/** A quiet link inside or under text. */
export function LinkText({ title, onPress, center }: { title: string; onPress: () => void; center?: boolean }) {
  return (
    <Pressable accessibilityRole="button" onPress={onPress} hitSlop={8} style={[styles.linkBox, center && { alignSelf: 'center' }]}>
      <Text style={styles.link}>{title}</Text>
    </Pressable>
  );
}

/* ---------- buttons ---------- */

export function Button({ title, onPress, icon, kind = 'primary', small, disabled, busy, tint = NEUTRAL, style, label }: {
  title: string;
  onPress: () => void;
  icon?: IconName;
  /** One primary per screen; `secondary` is the quiet one, `line` an outline on pictures. */
  kind?: 'primary' | 'secondary' | 'line';
  small?: boolean;
  disabled?: boolean;
  busy?: boolean;
  tint?: Tint;
  style?: StyleProp<ViewStyle>;
  /** For screen readers, when the title alone doesn't say enough. */
  label?: string;
}) {
  const inactive = !!(disabled || busy);
  const colour = kind === 'primary' ? C.onPlum : C.ink;
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={label ?? title}
      accessibilityState={{ disabled: inactive, busy: !!busy }}
      onPress={onPress}
      disabled={inactive}
      style={({ pressed }) => [
        styles.button, small && styles.buttonSmall,
        { backgroundColor: kind === 'primary' ? C.plum : kind === 'line' ? C.card : tint.patch },
        kind === 'line' && styles.buttonLine,
        inactive && { opacity: 0.5 }, pressed && { opacity: 0.8 }, style,
      ]}
    >
      {busy ? <ActivityIndicator color={colour} /> : (
        <>
          {icon && <Icon name={icon} size={small ? 18 : 20} color={colour} />}
          <Text style={[sans(small ? 14.5 : 16, '700'), { color: colour, flexShrink: 1 }]} numberOfLines={1}>{title}</Text>
        </>
      )}
    </Pressable>
  );
}

export function IconButton({ name, label, onPress, color = C.ink, size = 22, badge, disabled }: {
  name: IconName; label: string; onPress: () => void; color?: string; size?: number; badge?: number; disabled?: boolean;
}) {
  return (
    <Pressable accessibilityRole="button" accessibilityLabel={label} onPress={onPress} disabled={disabled}
      style={({ pressed }) => [styles.iconButton, pressed && { backgroundColor: C.soft }, disabled && { opacity: 0.4 }]}>
      <Icon name={name} size={size} color={color} />
      {badge ? <Badge n={badge} /> : null}
    </Pressable>
  );
}

export const Badge = ({ n }: { n: number }) => (
  <View style={styles.badge}><Text style={[sans(12, '700'), { color: C.onPlum }]}>{n}</Text></View>
);

/** A few choices side by side, one of them on. */
export function Segments<T extends string>({ options, value, onChange, wide, label }: {
  options: { value: T; label: string; icon?: IconName }[]; value: T; onChange: (v: T) => void; wide?: boolean; label: string;
}) {
  return (
    <View style={[styles.segments, wide && { alignSelf: 'stretch' }]} accessibilityRole="radiogroup" accessibilityLabel={label}>
      {options.map((o) => {
        const on = o.value === value;
        return (
          <Pressable key={o.value} accessibilityRole="radio" accessibilityState={{ selected: on }} accessibilityLabel={o.label} onPress={() => onChange(o.value)}
            style={[styles.segment, o.icon && { width: 44, paddingHorizontal: 0 }, wide && { flex: 1 }, on && styles.segmentOn]}>
            {o.icon ? <Icon name={o.icon} size={20} color={on ? C.ink : C.ink2} />
              : <Text numberOfLines={1} style={[sans(14, '600'), { color: on ? C.ink : C.ink2 }]}>{o.label}</Text>}
          </Pressable>
        );
      })}
    </View>
  );
}

export function Row({ title, sub, note, icon, left, onPress, chevron, checked, last, children }: {
  title: string; sub?: string; note?: string; icon?: IconName; left?: ReactNode; onPress?: () => void; chevron?: boolean; checked?: boolean; last?: boolean; children?: ReactNode;
}) {
  const inside = (
    <>
      {left ?? (icon && <Icon name={icon} size={22} />)}
      <View style={{ flex: 1, minWidth: 0 }}>
        <Text style={sans(16, '600')} numberOfLines={2}>{title}</Text>
        {sub ? <Text style={[sans(13.5), { color: C.ink2 }]} numberOfLines={2}>{sub}</Text> : null}
      </View>
      {note ? <Text style={[sans(14), { color: C.ink2, flexShrink: 0 }]}>{note}</Text> : null}
      {checked && <Icon name="check" size={20} color={C.plum} />}
      {chevron && <Icon name="next" size={18} color={C.plum} />}
      {children}
    </>
  );
  const style = [styles.row, last && { borderBottomWidth: 0 }];
  if (!onPress) return <View style={style}>{inside}</View>;
  return (
    <Pressable accessibilityRole="button" accessibilityState={checked === undefined ? undefined : { selected: checked }} onPress={onPress}
      style={({ pressed }) => [style, pressed && { opacity: 0.6 }]}>{inside}</Pressable>
  );
}

export function Toggle({ title, sub, value, onChange }: { title: string; sub?: string; value: boolean; onChange: (v: boolean) => void }) {
  return (
    <Pressable accessibilityRole="switch" accessibilityState={{ checked: value }} accessibilityLabel={title} onPress={() => onChange(!value)} style={styles.row}>
      <View style={{ flex: 1 }}>
        <Text style={sans(16, '600')}>{title}</Text>
        {sub ? <Text style={[sans(13.5), { color: C.ink2 }]}>{sub}</Text> : null}
      </View>
      <View style={[styles.track, value && { backgroundColor: C.ok }]}><View style={[styles.thumb, value && { transform: [{ translateX: 18 }] }]} /></View>
    </Pressable>
  );
}

export function Field({ label, style, ...input }: { label: string } & TextInputProps) {
  return (
    <View style={{ gap: 6, alignSelf: 'stretch' }}>
      <Text style={styles.caption}>{label}</Text>
      <TextInput accessibilityLabel={label} style={[styles.input, input.multiline && { minHeight: 110, textAlignVertical: 'top' }, style]} placeholderTextColor={C.ink2} {...input} />
    </View>
  );
}

export const Avatar = ({ handle, name, size = 22, ring }: { handle: string; name: string; size?: number; ring?: string }) => (
  <View style={[{ width: size, height: size, borderRadius: size * 0.36, backgroundColor: personColour(handle), alignItems: 'center', justifyContent: 'center' },
    ring !== undefined && { borderWidth: 2, borderColor: ring, width: size + 4, height: size + 4, borderRadius: (size + 4) * 0.36 }]}>
    <Text style={[sans(Math.round(size * 0.48), '700', 1.15), { color: '#fff8ef' }]}>{(name.trim()[0] ?? '?').toUpperCase()}</Text>
  </View>
);

export function KeyValue({ label, value }: { label: string; value: string }) {
  return (
    <View style={{ flexDirection: 'row', gap: 8, flexWrap: 'wrap' }}>
      <Text style={[styles.muted, { minWidth: 110 }]}>{label}</Text>
      <Text style={[sans(14), { flexShrink: 1 }]} selectable>{value}</Text>
    </View>
  );
}

/* ---------- screens ---------- */

/** A plain scrolling page: setup, uploads, results. */
export function Screen({ children, dock }: { children: ReactNode; dock?: ReactNode }) {
  const insets = useSafeAreaInsets();
  return (
    <KeyboardAvoidingView behavior="padding" style={{ flex: 1, backgroundColor: NEUTRAL.wash }}>
      <ScrollView contentContainerStyle={[styles.screen, { paddingBottom: dock ? 20 : 20 + insets.bottom }]} keyboardShouldPersistTaps="handled">{children}</ScrollView>
      {dock && <Dock>{dock}</Dock>}
    </KeyboardAvoidingView>
  );
}

/** The bar with a screen's main actions, always in the same place. */
export function Dock({ children, column }: { children: ReactNode; column?: boolean }) {
  const insets = useSafeAreaInsets();
  return <View style={[styles.dock, column && { flexDirection: 'column' }, { paddingBottom: 12 + insets.bottom }]}>{children}</View>;
}

export function TopBar({ title, onBack, children, ground = NEUTRAL.wash }: { title?: string; onBack?: () => void; children?: ReactNode; ground?: string }) {
  const insets = useSafeAreaInsets();
  return (
    <View style={[styles.topBar, { paddingTop: insets.top, height: 54 + insets.top, backgroundColor: ground }]}>
      {onBack && <IconButton name="back" label="Back" onPress={onBack} />}
      <Text style={[sans(16.5, '700'), { flex: 1, paddingLeft: onBack ? 2 : 12 }]} numberOfLines={1} accessibilityRole="header">{title ?? ''}</Text>
      {children}
    </View>
  );
}

/* ---------- a sheet from below ---------- */

export function Sheet({ onClose, children, tint, scroll = true, tall }: {
  onClose: () => void; children: ReactNode; tint?: Tint; scroll?: boolean; tall?: boolean;
}) {
  const insets = useSafeAreaInsets();
  const inside = <>{children}</>;
  return (
    <Modal transparent statusBarTranslucent navigationBarTranslucent animationType="slide" onRequestClose={onClose}>
      <GestureHandlerRootView style={{ flex: 1 }}>
        <KeyboardAvoidingView behavior="padding" style={{ flex: 1, justifyContent: 'flex-end' }}>
          <Pressable accessibilityLabel="Close" onPress={onClose} style={[StyleSheet.absoluteFill, { backgroundColor: C.scrim }]} />
          <View accessibilityViewIsModal style={[styles.sheet, tall && { height: '80%' }, tint && { backgroundColor: C.card }]}>
            <View style={styles.grab} />
            {scroll ? (
              <ScrollView keyboardShouldPersistTaps="handled" contentContainerStyle={{ paddingHorizontal: 18, paddingBottom: 20 + insets.bottom }}>{inside}</ScrollView>
            ) : <View style={{ flexShrink: 1, flexGrow: tall ? 1 : 0, paddingBottom: 16 + insets.bottom }}>{inside}</View>}
          </View>
        </KeyboardAvoidingView>
      </GestureHandlerRootView>
    </Modal>
  );
}

/* ---------- what just happened, with undo ---------- */

type Toast = (text: string, undo?: () => void) => void;
const ToastContext = createContext<Toast>(() => undefined);
export const useToast = () => useContext(ToastContext);

export function ToastProvider({ children }: { children: ReactNode }) {
  const [shown, setShown] = useState<{ text: string; undo?: () => void } | null>(null);
  const [fade] = useState(() => new Animated.Value(0));
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const insets = useSafeAreaInsets();
  const hide = useCallback(() => {
    Animated.timing(fade, { toValue: 0, duration: 180, useNativeDriver: true }).start(() => setShown(null));
  }, [fade]);
  const show = useCallback<Toast>((text, undo) => {
    if (timer.current) clearTimeout(timer.current);
    setShown({ text, undo });
    Animated.timing(fade, { toValue: 1, duration: 180, useNativeDriver: true }).start();
    timer.current = setTimeout(hide, undo ? 6000 : 3000);
  }, [fade, hide]);
  const value = useMemo(() => show, [show]);
  return (
    <ToastContext.Provider value={value}>
      {children}
      {shown && (
        <Animated.View pointerEvents="box-none" style={[styles.toastPlace, { bottom: 92 + insets.bottom, opacity: fade }]}>
          <View style={styles.toast} accessibilityLiveRegion="polite">
            <Text style={[sans(14.5, '600'), { color: '#fff8ef', flexShrink: 1 }]}>{shown.text}</Text>
            {shown.undo && (
              <Pressable accessibilityRole="button" hitSlop={12} onPress={() => { shown.undo?.(); hide(); }}>
                <Text style={[sans(14.5, '700'), { color: '#ffd9c9', textDecorationLine: 'underline' }]}>Undo</Text>
              </Pressable>
            )}
          </View>
        </Animated.View>
      )}
    </ToastContext.Provider>
  );
}

export const styles = StyleSheet.create({
  heading: { ...serif(24), marginBottom: 2 },
  body: sans(15.5),
  muted: { ...sans(14), color: C.ink2 },
  caption: { ...sans(13, '700'), color: C.ink2 },
  error: { ...sans(15, '600'), color: C.alert },
  linkBox: { minHeight: 44, justifyContent: 'center', alignSelf: 'flex-start' },
  link: { ...sans(15, '700'), color: C.plum, textDecorationLine: 'underline' },
  button: { minHeight: 50, borderRadius: 17, paddingHorizontal: 18, flexDirection: 'row', alignItems: 'center', justifyContent: 'center', gap: 8 },
  buttonSmall: { minHeight: 44, borderRadius: 14, paddingHorizontal: 14 },
  buttonLine: { borderWidth: 1.5, borderColor: C.line },
  iconButton: { width: 44, height: 44, borderRadius: 14, alignItems: 'center', justifyContent: 'center' },
  badge: { position: 'absolute', left: 27, top: 0, minWidth: 20, height: 20, paddingHorizontal: 5, borderRadius: 8, backgroundColor: C.plum, alignItems: 'center', justifyContent: 'center' },
  segments: { flexDirection: 'row', alignSelf: 'flex-start', backgroundColor: C.soft, borderRadius: 14, padding: 3 },
  segment: { minHeight: 44, borderRadius: 11, paddingHorizontal: 12, alignItems: 'center', justifyContent: 'center' },
  segmentOn: { backgroundColor: C.card, elevation: 1 },
  row: { minHeight: 56, flexDirection: 'row', alignItems: 'center', gap: 12, paddingVertical: 6, borderBottomWidth: 1, borderBottomColor: C.line },
  track: { width: 46, height: 28, borderRadius: 11, backgroundColor: C.ink3, padding: 3 },
  thumb: { width: 22, height: 22, borderRadius: 8, backgroundColor: '#fff' },
  input: { ...sans(16.5), lineHeight: undefined, minHeight: 50, borderRadius: 14, paddingHorizontal: 14, paddingVertical: 10, backgroundColor: C.card, borderWidth: 1, borderColor: 'rgba(62,41,51,0.28)' },
  screen: { padding: 16, gap: 14 },
  dock: { flexDirection: 'row', gap: 8, paddingHorizontal: 14, paddingTop: 10, backgroundColor: C.card, borderTopWidth: 1, borderTopColor: C.line },
  topBar: { flexDirection: 'row', alignItems: 'center', gap: 2, paddingLeft: 4, paddingRight: 8 },
  sheet: { maxHeight: '90%', backgroundColor: C.card, borderTopLeftRadius: 24, borderTopRightRadius: 24, paddingTop: 10 },
  grab: { width: 40, height: 4, borderRadius: 2, backgroundColor: C.line, alignSelf: 'center', marginBottom: 12 },
  toastPlace: { position: 'absolute', left: 0, right: 0, alignItems: 'center', paddingHorizontal: 24 },
  toast: { flexDirection: 'row', gap: 16, alignItems: 'center', backgroundColor: C.ink, borderRadius: 14, paddingHorizontal: 18, paddingVertical: 11 },
});
