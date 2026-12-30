#!/usr/bin/env python3
"""Shows which rule files a real agent sends to its model for a project group task, against a fake model on 127.0.0.1.

    python3 probe.py claude [path to claude]
    python3 probe.py agy    [path to agy]

It uses a throwaway home and a made-up key, so no login is read and no quota is spent. Every rule file holds its own
MARK_… word; what is printed are the marks found in what the agent sent.
"""
import http.server, json, os, pathlib, re, shutil, subprocess, sys, tempfile, threading

KIND = sys.argv[1] if len(sys.argv) > 1 else ''
if KIND not in ('claude', 'agy'):
    sys.exit(__doc__)
BIN = sys.argv[2] if len(sys.argv) > 2 else shutil.which(KIND)
if not BIN:
    sys.exit(f'{KIND} not found, pass its path')
# Resolved, as /tmp is itself a link on macOS, and only the links made below may matter.
LAB = pathlib.Path(tempfile.mkdtemp(prefix='rules-probe-')).resolve()
SEEN = []


class Fake(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def answer(self, kind, body):
        self.send_response(200)
        self.send_header('content-type', kind)
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        SEEN.append((self.path, {}))
        self.answer('application/json', b'{"models":[]}')

    def do_POST(self):
        raw = self.rfile.read(int(self.headers.get('content-length', 0)))
        try:
            body = json.loads(raw or b'{}')
        except ValueError:
            body = {}
        SEEN.append((self.path, body))
        if KIND == 'agy':
            return self.gemini()
        if 'count_tokens' in self.path:
            return self.answer('application/json', b'{"input_tokens":10}')
        usage = {'input_tokens': 1, 'output_tokens': 1}
        events = [
            {'type': 'message_start', 'message': {'id': 'm', 'type': 'message', 'role': 'assistant', 'model': body.get('model'),
                                                  'content': [], 'stop_reason': None, 'stop_sequence': None, 'usage': usage}},
            {'type': 'content_block_start', 'index': 0, 'content_block': {'type': 'text', 'text': ''}},
            {'type': 'content_block_delta', 'index': 0, 'delta': {'type': 'text_delta', 'text': 'ok'}},
            {'type': 'content_block_stop', 'index': 0},
            {'type': 'message_delta', 'delta': {'stop_reason': 'end_turn', 'stop_sequence': None}, 'usage': {'output_tokens': 1}},
            {'type': 'message_stop'},
        ]
        self.answer('text/event-stream', ''.join(f"event: {e['type']}\ndata: {json.dumps(e)}\n\n" for e in events).encode())

    def gemini(self):
        r = json.dumps({'candidates': [{'content': {'role': 'model', 'parts': [{'text': 'ok'}]}, 'finishReason': 'STOP', 'index': 0}],
                        'usageMetadata': {'promptTokenCount': 1, 'candidatesTokenCount': 1, 'totalTokenCount': 2},
                        'modelVersion': 'fake'}).encode()
        if 'stream' in self.path:
            return self.answer('text/event-stream', b'data: ' + r + b'\r\n\r\n')
        self.answer('application/json', r)


server = http.server.ThreadingHTTPServer(('127.0.0.1', 0), Fake)
threading.Thread(target=server.serve_forever, daemon=True).start()
URL = f'http://127.0.0.1:{server.server_port}'


def base_env(home):
    return {'PATH': '/usr/bin:/bin:/usr/sbin:/sbin', 'HOME': str(home), 'LANG': 'C.UTF-8'}


def ask_claude(cwd, home):
    env = base_env(home) | {
        'CLAUDE_CONFIG_DIR': str(home / 'cfg'), 'ANTHROPIC_BASE_URL': URL, 'ANTHROPIC_API_KEY': 'fake-key',
        'DISABLE_TELEMETRY': '1', 'DISABLE_AUTOUPDATER': '1', 'CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC': '1'}
    message = {'type': 'user', 'message': {'role': 'user', 'content': [{'type': 'text', 'text': 'hello'}]}}
    p = subprocess.run([BIN, '-p', '--input-format', 'stream-json', '--output-format', 'stream-json', '--verbose',
                        '--permission-prompt-tool', 'stdio', '--permission-mode', 'default', '--model', 'claude-sonnet-5-5'],
                       cwd=cwd, env=env, input=json.dumps(message) + '\n', text=True, capture_output=True, timeout=90)
    return (p.stdout + p.stderr)[-600:]


def ask_agy(cwd, home):
    gemini = home / 'gemini'
    (gemini / 'antigravity-cli').mkdir(parents=True)
    (gemini / 'antigravity-cli' / 'settings.json').write_text(json.dumps({'modelProvider': 'gemini'}))
    # Nothing but the fake may be reached: every other address goes to a port nobody listens on.
    env = base_env(home) | {
        'GEMINI_API_KEY': 'fake-key', 'GOOGLE_GEMINI_BASE_URL': URL,
        'HTTPS_PROXY': 'http://127.0.0.1:1', 'HTTP_PROXY': 'http://127.0.0.1:1', 'NO_PROXY': '127.0.0.1,localhost'}
    err = open(home / 'err', 'w+')
    p = subprocess.Popen([BIN, 'acp', '--gemini-dir', str(gemini)], cwd=cwd, env=env, text=True,
                         stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=err)
    stop = threading.Timer(90, p.kill)
    stop.start()

    def call(n, method, params):
        p.stdin.write(json.dumps({'jsonrpc': '2.0', 'id': n, 'method': method, 'params': params}) + '\n')
        p.stdin.flush()
        for line in p.stdout:
            try:
                d = json.loads(line)
            except ValueError:
                continue
            if d.get('id') == n and 'method' not in d:
                if 'error' in d:
                    raise RuntimeError(f"{method}: {d['error']}")
                return d['result']
        raise RuntimeError(f'{method}: agy ended')

    try:
        call(1, 'initialize', {'protocolVersion': 1, 'clientCapabilities': {
            'fs': {'readTextFile': False, 'writeTextFile': False}, 'terminal': False}})
        session = call(2, 'session/new', {'cwd': str(cwd), 'mcpServers': []})['sessionId']
        call(3, 'session/prompt', {'sessionId': session, 'prompt': [{'type': 'text', 'text': 'hello'}]})
        said = ''
    except (RuntimeError, OSError) as e:
        said = str(e)
    stop.cancel()
    p.kill()
    p.wait()
    err.seek(0)
    return said + err.read()[-600:]


# What lies at the top of the project group.
CASES = {
    'only AGENTS.md': {'AGENTS.md': 'MARK_AGENTS\n'},
    'only CLAUDE.md': {'CLAUDE.md': 'MARK_CLAUDE\n'},
    'CLAUDE.md is just @AGENTS.md': {'AGENTS.md': 'MARK_AGENTS\n', 'CLAUDE.md': '@AGENTS.md\n'},
    'CLAUDE.md with its own text and @AGENTS.md': {'AGENTS.md': 'MARK_AGENTS\n', 'CLAUDE.md': 'MARK_CLAUDE\n\n@AGENTS.md\n'},
    'both, no reference': {'AGENTS.md': 'MARK_AGENTS\n', 'CLAUDE.md': 'MARK_CLAUDE\n'},
}

print(subprocess.run([BIN, '--version'], env=base_env(LAB), text=True, capture_output=True).stdout.strip())
for i, (name, files) in enumerate(CASES.items()):
    group, task = LAB / f'group{i}', LAB / f'task{i}'
    # Two repositories make it a project group; the task's folder links the rest, as linkGroup does (decision 0138).
    for repo in ('web', 'api'):
        subprocess.run(['git', 'init', '-q', str(group / repo)], check=True)
        (task / repo).mkdir(parents=True)
    for f, text in files.items():
        (group / f).write_text(text)
        (task / f).symlink_to(group / f)
    for where, cwd in (('in the group itself', group), ("in a task's own folder", task)):
        home = LAB / f'home{i}{cwd.name}'
        home.mkdir()
        SEEN.clear()
        said = (ask_claude if KIND == 'claude' else ask_agy)(cwd, home)
        asked = [b for _, b in SEEN if b.get('messages') or b.get('contents')]
        marks = sorted(set(re.findall(r'MARK_[A-Z]+', json.dumps(asked))))
        print(f'{name} | {where} | ' + (', '.join(marks) or 'none' if asked else f'NO REQUEST REACHED THE FAKE MODEL: {said}'))
shutil.rmtree(LAB, ignore_errors=True)
