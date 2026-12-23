import * as Linking from 'expo-linking';
import { type Href, router } from 'expo-router';
import { useEffect, useState } from 'react';

import { keep, peekKept } from '@/rift/kept';

const KEY = 'layout.at';
type Kept = { url: string | null; href: string };

// useResume brings the user back to where they were when Android built the screens anew, which starts at the first page.
// A link that was not there before is where they want to go instead.
export function useResume(href: string) {
  const [url, setUrl] = useState<string | null>();
  useEffect(() => {
    let live = true;
    const before = peekKept<Kept>(KEY);
    Linking.getInitialURL().then(
      (now) => {
        if (!live) return;
        setUrl(now);
        if (before && before.url === now) router.navigate(before.href as Href);
      },
      () => {},
    );
    return () => {
      live = false;
    };
  }, []);
  useEffect(() => {
    if (url !== undefined) keep(KEY, { url, href } satisfies Kept);
  }, [url, href]);
}
