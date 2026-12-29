// webIcons points the page's icon links at the test edition's own set, so its tab is told from the release one's.
export function webIcons(html: string, edition: string | undefined): string {
  return edition
    ? html.replaceAll('/assets/web/icon-', `/assets/web/icon-${edition}-`)
    : html;
}
