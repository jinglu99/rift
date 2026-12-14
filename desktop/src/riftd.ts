import http from 'node:http';
import os from 'node:os';
import path from 'node:path';

export function defaultSocketPath(): string {
  return (
    process.env.RIFTD_SOCKET ?? path.join(os.homedir(), '.rift', 'riftd.sock')
  );
}

export function riftdGet<T>(
  urlPath: string,
  socketPath = defaultSocketPath(),
): Promise<T> {
  return new Promise((resolve, reject) => {
    const req = http.get({ socketPath, path: urlPath }, (res) => {
      let body = '';
      res.setEncoding('utf8');
      res.on('data', (c) => (body += c));
      res.on('end', () => {
        if (res.statusCode !== 200) {
          reject(new Error(`riftd ${res.statusCode}: ${body.trim()}`));
          return;
        }
        try {
          resolve(JSON.parse(body) as T);
        } catch (e) {
          reject(e);
        }
      });
    });
    req.on('error', reject);
  });
}
