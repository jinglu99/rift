import { Image, type ImageProps, type ImageSource } from 'expo-image';
import { useMemo, useState } from 'react';
import { StyleSheet, View } from 'react-native';
import { WebView } from 'react-native-webview';

const svgData = /^data:image\/svg\+xml[^,]*;base64,([A-Za-z0-9+/=]+)$/;

// movingSvg returns the base64 of an SVG data URL that is animated, or ''.
export function movingSvg(url: string): string {
  const data = svgData.exec(url)?.[1] ?? '';
  try {
    return /<(\w+:)?(animate|set\b)|@(-webkit-)?keyframes/.test(atob(data))
      ? data
      : '';
  } catch {
    // Damaged: the image view says so, instead of the page failing.
    return '';
  }
}

// Nothing but the image, which as an <img> runs no script and loads nothing itself.
const page = (svg: string, fit: string, at: string) =>
  `<!doctype html><meta name="viewport" content="width=device-width">` +
  `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'">` +
  `<style>html,body{margin:0;height:100%;overflow:hidden}img{display:block;width:100%;height:100%;object-fit:${fit};object-position:${at}}</style>` +
  `<img src="data:image/svg+xml;base64,${svg}">`;

// TaskImage is an image of a task. The image view only draws how an SVG begins, so one that moves is played by a web view
// laid over it; that takes a data URL.
export function TaskImage(
  props: Omit<ImageProps, 'source' | 'contentFit' | 'contentPosition'> & {
    source: ImageSource | undefined;
    contentFit: 'contain' | 'cover';
    contentPosition?: 'left';
  },
) {
  const { style, ...image } = props;
  const url = props.source?.uri ?? '';
  const svg = useMemo(() => movingSvg(url), [url]);
  const [playing, setPlaying] = useState('');
  if (!svg) return <Image {...image} style={style} />;
  return (
    <View style={[style, styles.clip]}>
      <Image
        {...image}
        style={[styles.fill, playing === svg && styles.hidden]}
      />
      <View pointerEvents="none" style={styles.fill}>
        <WebView
          testID="moving-image"
          source={{
            html: page(
              svg,
              props.contentFit,
              props.contentPosition ?? 'center',
            ),
          }}
          originWhitelist={['about:*']}
          onShouldStartLoadWithRequest={(r) => r.url.startsWith('about:')}
          javaScriptEnabled={false}
          setSupportMultipleWindows={false}
          allowFileAccess={false}
          domStorageEnabled={false}
          incognito
          scrollEnabled={false}
          onLoadEnd={() => setPlaying(svg)}
          style={styles.clear}
        />
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  clip: { overflow: 'hidden' },
  fill: { ...StyleSheet.absoluteFill },
  hidden: { opacity: 0 },
  clear: { backgroundColor: 'transparent' },
});
