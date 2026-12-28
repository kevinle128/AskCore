#!/usr/bin/env python3
"""Run-scoped helper for the verify-ask skill.

    askv.py build                    build ./cmd/tui to $ASKV_BIN (default /tmp/askv/ask)
    askv.py new-run [--gated]        make an isolated run; print its JSON (run, home, work, evidence, bin)
    askv.py doctor RUN               read-only check that the run is worth driving
    askv.py acp RUN [--text TEXT]    drive `ask acp` over stdio with the faux provider; save the transcript
    askv.py loop RUN                 drive a model that repeats tool calls through every client; check reminders and stops
    askv.py cleanup RUN              stop this run's leader, delete its home and work; keep the evidence

RUN is the `run` id printed by new-run. Every run owns /tmp/askv-<RUN>/{home,work} (short path:
the leader socket path must stay short) and /tmp/ask-verify-evidence/<RUN>/ (never deleted here).
"""
import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import threading
import time

ROOT = Path(__file__).resolve().parents[4]
BIN = Path(os.environ.get('ASKV_BIN', '/tmp/askv/ask'))
EVIDENCE_ROOT = Path('/tmp/ask-verify-evidence')


def run_dir(run):
    return Path('/tmp') / f'askv-{run}'


def child_env(run, **extra):
    env = {k: v for k, v in os.environ.items() if not k.startswith('ASK_')}
    for k in list(env):
        if any(s in k.upper() for s in ('API_KEY', 'TOKEN', 'SECRET', 'PASSWORD', 'CREDENTIAL')):
            del env[k]
    env['ASK_HOME'] = str(run_dir(run) / 'home')
    env.update(extra)
    return env


def ask(run, *args, stdin=None, faux=False, cwd=None, timeout=60):
    extra = {'ASK_FAUX': '1'} if faux else {}
    return subprocess.run([str(BIN), *args], input=stdin, capture_output=True, text=True, timeout=timeout,
                          env=child_env(run, **extra), cwd=cwd or run_dir(run) / 'work')


def cmd_build(_):
    BIN.parent.mkdir(parents=True, exist_ok=True)
    subprocess.run(['go', 'build', '-o', str(BIN), './cmd/tui'], cwd=ROOT, check=True)
    print(BIN)


def cmd_new_run(args):
    d = Path(tempfile.mkdtemp(prefix='askv-', dir='/tmp'))
    run = d.name[len('askv-'):]
    (d / 'home').mkdir(mode=0o700)
    (d / 'work').mkdir()
    if args.gated:
        (d / 'work' / '.ask').mkdir()
        (d / 'work' / '.ask' / 'settings.json').write_text('{"thinkingFold": "collapsed"}\n')
    evidence = EVIDENCE_ROOT / run
    evidence.mkdir(parents=True)
    print(json.dumps({'run': run, 'home': str(d / 'home'), 'work': str(d / 'work'),
                      'evidence': str(evidence), 'bin': str(BIN)}))


def cmd_doctor(args):
    run, problems = args.run, []
    d = run_dir(run)
    if not d.is_dir():
        sys.exit(f'FAIL no run dir {d}; run new-run first')
    if not BIN.is_file():
        sys.exit(f'FAIL no binary at {BIN}; run build first')
    v = json.loads(ask(run, 'version', '--json').stdout)
    head = subprocess.run(['git', 'rev-parse', '--short=12', 'HEAD'], cwd=ROOT, capture_output=True, text=True).stdout.strip()
    if not v['build'].startswith(head):
        problems.append(f"binary build {v['build']} is not HEAD {head}: rebuild")
    st = ask(run, 'settings', 'show', '--json')
    if st.returncode != 0:
        problems.append(f'ask settings show exit {st.returncode}: {st.stderr.strip()}')
    else:
        home = json.loads(st.stdout)['home']
        if home != str(d / 'home') and os.path.realpath(home) != os.path.realpath(d / 'home'):
            problems.append(f'binary resolves ASK_HOME to {home}, not this run home')
    lead = ask(run, 'leader', 'status')
    if lead.returncode == 0:
        problems.append('a leader already runs for this home; the run is not fresh')
    if shutil.which('tui-test') is None:
        print('WARN tui-test missing: the TUI journey needs e2e/tui/run.py prerequisites')
    print(f"build={v['build']} head={head} home={d / 'home'} binary_ok={not problems}")
    if problems:
        sys.exit('FAIL ' + '; '.join(problems))
    print('OK')


def cmd_acp(args):
    run = args.run
    d = run_dir(run)
    evidence = EVIDENCE_ROOT / run
    work = str(d / 'work')
    p = subprocess.Popen([str(BIN), 'acp'], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                         text=True, env=child_env(run, ASK_FAUX='1'), cwd=work)
    log = []

    def send(i, method, params):
        line = json.dumps({'jsonrpc': '2.0', 'id': i, 'method': method, 'params': params})
        log.append({'dir': 'out', 'msg': json.loads(line)})
        p.stdin.write(line + '\n')
        p.stdin.flush()
        while True:
            raw = p.stdout.readline()
            if not raw:
                sys.exit(f'FAIL ask acp closed stdout before answering {method}')
            msg = json.loads(raw)
            log.append({'dir': 'in', 'msg': msg})
            if msg.get('id') == i:
                return msg

    send(1, 'initialize', {'protocolVersion': 1})
    sid = send(2, 'session/new', {'cwd': work, 'mcpServers': []})['result']['sessionId']
    reply = send(3, 'session/prompt', {'sessionId': sid, 'prompt': [{'type': 'text', 'text': args.text}]})
    p.stdin.close()
    code = p.wait(timeout=30)
    (evidence / 'acp-transcript.jsonl').write_text(''.join(json.dumps(e) + '\n' for e in log))
    updates = [e['msg']['params']['update'] for e in log if e['dir'] == 'in' and e['msg'].get('method') == 'session/update']
    kinds = sorted({u.get('sessionUpdate', '?') for u in updates})
    text = json.dumps(updates)
    stop = reply.get('result', {}).get('stopReason')
    ok = stop == 'end_turn' and code == 0 and args.text.removeprefix('echo ') in text
    print(json.dumps({'stopReason': stop, 'exit': code, 'update_kinds': kinds, 'updates': len(updates), 'ok': ok}))
    if not ok:
        sys.exit('FAIL acp journey; see ' + str(evidence / 'acp-transcript.jsonl'))


def cmd_loop(args):
    """Drive the tool-loop guard through print, JSON, ACP, connect and the TUI with a fake local model."""
    run, d = args.run, run_dir(args.run)
    evidence, work, log = EVIDENCE_ROOT / run, d / 'work', d / 'requests.jsonl'
    (work / 'a.txt').write_text('x')
    log.write_text('')
    server = subprocess.Popen([sys.executable, '-I', str(Path(__file__).with_name('loop_model.py')), '0', str(log)],
                              stdout=subprocess.PIPE, text=True)
    port = int(server.stdout.readline())
    models = d / 'home' / 'models.json'

    def offer(*ids):
        models.write_text(json.dumps({'providers': {'local': {
            'baseUrl': f'http://127.0.0.1:{port}/v1', 'api': 'openai-completions', 'apiKey': 'x',
            'models': [{'id': i} for i in ids]}}}))
        models.chmod(0o600)

    # HOME of the run keeps the skills and the context files of the user out of the requests.
    env = child_env(run, HOME=str(d), ASK_DISABLE_MODEL_REFRESH='1', TERM='xterm-256color')
    results, bad = {}, []

    def cli(*argv, stdin=''):
        return subprocess.run([str(BIN), *argv], input=stdin, capture_output=True, text=True, timeout=60, env=env, cwd=work)

    def check(name, steps, before, **seen):
        """steps is the number of loop requests, before the requests that had a new reminder in front of them."""
        reqs = [json.loads(line) for line in log.read_text().splitlines()]
        log.write_text('')
        loop = [r for r in reqs if r['prompt'] == 'work on it']
        got = {'steps': len(loop), 'reminder_before_request': [r['step'] for r in loop if r['reminders']],
               'most_reminders_at_once': max([len(r['reminders']) for r in loop] or [0])}
        want = {'steps': steps, 'reminder_before_request': before, 'most_reminders_at_once': 1}
        for key, (value, expected) in seen.items():
            got[key], want[key] = value, expected
        ok = got == want
        results[name] = {'ok': ok, 'got': got, **({} if ok else {'want': want})}
        if not ok:
            bad.append(name)
        (evidence / f'loop-{name}-requests.json').write_text(json.dumps(reqs, indent=1))

    line = 'Error: The agent repeated the same tool calls without progress.'
    tmux = ['tmux', '-L', f'askv-{run}']
    try:
        offer('same', 'slow', 'abab', 'changing', 'batch')
        for model, steps, before, code in (('same', 10, [4, 6, 9], 1), ('abab', 11, [5, 7, 10], 1),
                                           ('changing', 41, [4, 6, 9], 0), ('batch', 41, [4, 6, 9], 0)):
            p = cli('-p', 'work on it', '--model', 'local/' + model)
            check('print-' + model, steps, before, exit=(p.returncode, code), error_line=(line in p.stderr, code == 1))
        p = cli('-p', 'work on it', '--mode', 'json', '--model', 'local/same')
        ends = [e['reason'] for e in map(json.loads, p.stdout.splitlines()) if e['type'] == 'cycle_end']
        check('json', 10, [4, 6, 9], exit=(p.returncode, 0), cycle_end=(ends, ['tool-loop']))

        for name, model, follow, want in (
                ('acp', 'same', False, ('max_turn_requests', 'tool-loop')),
                ('acp-queued-message', 'slow', True, ('end_turn', 'completed'))):
            answer = acp_loop(env, work, log, model, follow)
            result = answer.get('result', {})
            reason = result.get('_meta', {}).get('ask.dev/stop', {}).get('reason')
            ran = '"prompt": "say queued"' in log.read_text()
            check(name, 10, [4, 6, 9], answer=((result.get('stopReason'), reason), want), queued_message_ran=(ran, follow))

        # connect and the TUI take the only usable model.
        offer('same')
        p = cli('connect', stdin='work on it\n')
        (evidence / 'loop-connect.txt').write_text(p.stdout + p.stderr)
        tail = [' '.join(x.split()[2:]) for x in p.stdout.splitlines() if x.startswith('result ')]
        check('connect', 10, [4, 6, 9], result=(tail, ['stop=max_turn_requests reason=tool-loop']))

        if shutil.which('tmux') is None:
            results['tui'] = {'skipped': 'tmux is not on PATH'}
        else:
            subprocess.run([*tmux, '-f', '/dev/null', 'new-session', '-d', '-s', 'ask', '-x', '110', '-y', '40', '-c', str(work),
                            'env', '-i', *(f'{k}={env[k]}' for k in ('HOME', 'PATH', 'TERM', 'ASK_HOME', 'ASK_DISABLE_MODEL_REFRESH')),
                            str(BIN)], check=True)
            wait_screen(tmux, 'Ask anything')
            subprocess.run([*tmux, 'send-keys', '-t', 'ask', 'work on it'], check=True)
            wait_screen(tmux, 'work on it')
            subprocess.run([*tmux, 'send-keys', '-t', 'ask', 'Enter'], check=True)
            screen = wait_screen(tmux, 'Send a prompt to go on.', 'CAP 40 REACHED')
            (evidence / 'loop-tui.txt').write_text(screen)
            notice = 'Error (tool-loop): The agent repeated the same tool calls without progress.'
            check('tui', 10, [4, 6, 9], notice=(notice in screen, True))
    finally:
        subprocess.run([*tmux, 'kill-server'], capture_output=True) if shutil.which('tmux') else None
        server.terminate()
        server.wait()
        cli('leader', 'stop')
        (evidence / 'loop.json').write_text(json.dumps(results, indent=1))
    print(json.dumps(results, indent=1))
    if bad:
        sys.exit('FAIL ' + ', '.join(bad))
    print('OK')


def wait_screen(tmux, *texts, timeout=30):
    """Return the TUI screen as soon as it shows one of texts."""
    end = time.time() + timeout
    while time.time() < end:
        screen = subprocess.run([*tmux, 'capture-pane', '-p', '-t', 'ask'], capture_output=True, text=True).stdout
        if any(t in screen for t in texts):
            return screen
        time.sleep(0.1)
    sys.exit(f'FAIL the TUI did not show {texts} in {timeout} s; last screen:\n{screen}')


def acp_loop(env, work, log, model, follow):
    """Send one looping prompt over ACP. With follow, queue a follow-up message while the loop runs."""
    p = subprocess.Popen([str(BIN), 'acp'], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                         text=True, env=env, cwd=work)
    guard = threading.Timer(60, p.kill)
    guard.start()

    def send(i, method, params):
        p.stdin.write(json.dumps({'jsonrpc': '2.0', 'id': i, 'method': method, 'params': params}) + '\n')
        p.stdin.flush()

    def answer(i):
        for raw in p.stdout:
            msg = json.loads(raw)
            if msg.get('id') == i and 'method' not in msg:
                return msg
        sys.exit('FAIL ask acp closed stdout before the answer')

    try:
        send(1, 'initialize', {'protocolVersion': 1})
        answer(1)
        send(2, 'session/new', {'cwd': str(work), 'mcpServers': [], '_meta': {'ask.dev/session': {'model': 'local/' + model}}})
        sid = answer(2)['result']['sessionId']
        send(3, 'session/prompt', {'sessionId': sid, 'prompt': [{'type': 'text', 'text': 'work on it'}]})
        if follow:
            while len(log.read_text().splitlines()) < 3 and p.poll() is None:
                time.sleep(0.05)
            send(4, '_ask/session/follow_up', {'sessionId': sid, 'content': [{'type': 'text', 'text': 'say queued'}]})
        out = answer(3)
        p.stdin.close()
        p.wait()
        return out
    finally:
        guard.cancel()
        p.kill()


def cmd_cleanup(args):
    run = args.run
    d = run_dir(run)
    if not d.is_dir():
        print('nothing to clean')
        return
    if BIN.is_file():
        ask(run, 'leader', 'stop')
        time.sleep(0.2)
        left = ask(run, 'leader', 'status')
        if left.returncode == 0:
            sys.exit('FAIL leader for this run still alive after stop; kill the PID in `ask leader status` by hand')
    shutil.rmtree(d)
    print(f'removed {d}; evidence kept at {EVIDENCE_ROOT / run}')


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest='cmd', required=True)
    sub.add_parser('build').set_defaults(fn=cmd_build)
    n = sub.add_parser('new-run')
    n.add_argument('--gated', action='store_true', help='put .ask/settings.json in the work folder (trust gate)')
    n.set_defaults(fn=cmd_new_run)
    for name, fn in (('doctor', cmd_doctor), ('loop', cmd_loop), ('cleanup', cmd_cleanup)):
        sub.add_parser(name).add_argument('run')
        sub.choices[name].set_defaults(fn=fn)
    a = sub.add_parser('acp')
    a.add_argument('run')
    a.add_argument('--text', default='echo hi')
    a.set_defaults(fn=cmd_acp)
    args = ap.parse_args()
    args.fn(args)


if __name__ == '__main__':
    main()
