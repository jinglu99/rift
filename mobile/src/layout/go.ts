import { type Href, router } from 'expo-router';

export const goBack = () =>
  router.canGoBack() ? router.back() : router.replace('/');

export const openNew = (device?: string) =>
  router.push({ pathname: '/new', params: device ? { device } : {} });

// open shows something from a list. Beside the list it takes the place of what is open there, so that Back leaves the
// list instead of walking through everything that was looked at.
export const open = (href: Href, instead: boolean) =>
  instead ? router.replace(href) : router.push(href);
