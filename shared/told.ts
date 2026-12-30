type Store = Pick<Storage, 'getItem' | 'setItem'>;

const KEPT = 50;

// Told remembers what the user was told of, also over a restart of this client.
export class Told {
  private ids: string[] = [];

  constructor(
    private store: Store,
    private key: string,
  ) {
    try {
      const v: unknown = JSON.parse(store.getItem(key) ?? '[]');
      if (Array.isArray(v)) this.ids = v.map(String);
    } catch {
      // It may be told of once more.
    }
  }

  // first is whether id is news, which it is no longer afterwards.
  first(id: string): boolean {
    if (this.ids.includes(id)) return false;
    this.ids = [...this.ids, id].slice(-KEPT);
    try {
      this.store.setItem(this.key, JSON.stringify(this.ids));
    } catch {
      // As above.
    }
    return true;
  }
}
