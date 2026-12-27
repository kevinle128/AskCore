#!/usr/bin/env python3
"""Fake local model for `askv.py loop`: it calls tools again and again and never stops by itself before CAP steps.

    loop_model.py PORT LOG

It serves the OpenAI chat-completions wire on 127.0.0.1. The model id selects the script. Each request adds
one JSON line to LOG: the step, the prompt, and the system reminders at the end of the request.
A prompt that starts with `say` gets a plain answer.
"""
import json
import sys
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

CAP = 40
LS, B, R = ('ls', {'path': '.'}), ('bash', {'command': 'echo B'}), ('bash', {'command': 'echo $RANDOM$RANDOM$RANDOM'})
SCRIPTS = {'same': [[LS]], 'slow': [[LS]], 'abab': [[LS], [B]], 'changing': [[R]], 'batch': [[LS, R]]}
LOG = sys.argv[2]


def text(m):
    c = m.get('content') or ''
    return c if isinstance(c, str) else ''.join(p.get('text', '') for p in c)


def is_reminder(m):
    return m['role'] == 'user' and '<system-reminder>' in text(m)


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def do_POST(self):
        req = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
        msgs, model = req['messages'], req['model']
        last = max(i for i, m in enumerate(msgs) if m['role'] == 'user' and not is_reminder(m))
        n = sum(1 for m in msgs[last:] if m['role'] == 'assistant' and m.get('tool_calls'))
        tail = []
        for m in reversed(msgs):
            if not is_reminder(m):
                break
            tail.insert(0, text(m))
        prompt = text(msgs[last])
        with open(LOG, 'a') as f:
            f.write(json.dumps({'model': model, 'step': n + 1, 'prompt': prompt, 'reminders': tail}) + '\n')
        if model == 'slow':
            time.sleep(0.3)
        self.send_response(200)
        self.send_header('Content-Type', 'text/event-stream')
        self.end_headers()
        if n >= CAP or prompt.startswith('say'):
            self.event({'role': 'assistant', 'content': f'CAP {CAP} REACHED' if n >= CAP else prompt})
            self.event({}, 'stop')
        else:
            script = SCRIPTS[model]
            self.event({'role': 'assistant', 'tool_calls': [
                {'index': i, 'id': f'c{time.time_ns()}_{i}', 'type': 'function',
                 'function': {'name': name, 'arguments': json.dumps(args)}}
                for i, (name, args) in enumerate(script[n % len(script)])]})
            self.event({}, 'tool_calls')
        self.wfile.write(b'data: [DONE]\n\n')

    def event(self, delta, finish=None):
        self.wfile.write(('data: ' + json.dumps({
            'id': 'x', 'object': 'chat.completion.chunk', 'created': 1, 'model': 'x',
            'choices': [{'index': 0, 'delta': delta, 'finish_reason': finish}]}) + '\n\n').encode())


if __name__ == '__main__':
    server = ThreadingHTTPServer(('127.0.0.1', int(sys.argv[1])), Handler)
    print(server.server_address[1], flush=True)
    server.serve_forever()
