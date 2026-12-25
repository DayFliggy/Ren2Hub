"""保持原有并发度验证日志计数修复，任何竞争或断言失败均阻断。"""
from __future__ import annotations

import argparse
from collections import Counter
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import time

from native_restored import RACE_IMAGE as IMAGE, InvalidEvidence, digest, regular_path, require, verified_race_source_root

STAGE = 'known_upstream_logger_race'
MANIFEST = 'scripts/testing/known_upstream_logger_race.json'
FROZEN_MANIFEST = '1d2ce21f80a8bdde288c3daadb98f4b4403984d5585fb8d4511258596332b268'
DOCKER = ['sudo', '-n', 'docker', '--host', 'unix:///var/run/docker.sock']
PREFIX = 'github.com/QuantumNous/new-api/'


def function_body(path, name):
    matches = re.findall(r'^func ' + re.escape(name) + r'\([^\n]*\{.*?^}', path.read_text(), re.M | re.S)
    require(len(matches) == 1, 'logger_function_missing_or_ambiguous')
    return matches[0]


def load_manifest(root):
    path = regular_path(root, MANIFEST)
    require(digest(path) == FROZEN_MANIFEST, 'logger_frozen_manifest_changed')
    data = json.loads(path.read_text())
    require(digest(regular_path(root, 'logger/logger.go')) == data['logger_sha256'], 'logger_source_changed')
    for inventory in ('fixture_functions', 'local_fixture_functions', 'current_functions'):
        for key, expected in data[inventory].items():
            name, function = key.split(':')
            actual = hashlib.sha256(function_body(regular_path(root, name), function).encode()).hexdigest()
            require(actual == expected, 'logger_test_or_function_changed')
    for name, expected in data['local_fixture_files'].items():
        require(digest(regular_path(root, name)) == expected, 'logger_fixture_file_changed')
    return data, FROZEN_MANIFEST


def allowed_output(line, group):
    package = PREFIX + group['package']
    names = '|'.join(re.escape(name) for name in group['nodes'])
    common = [r'=== (?:RUN   |PAUSE |CONT  )(' + names + ')',
              r'\s*--- PASS: (' + names + r') \([0-9.]+s\)',
              'PASS', r'ok  \t' + re.escape(package) + r'\t[0-9.]+s']
    timestamp = r'\[(?:INFO|ERR)\] [0-9]{4}/[0-9]{2}/[0-9]{2} - [0-9:]{8} \| SYSTEM \| '
    if group['id'] == 'stream':
        common.append(timestamp + r'stream ended: reason=(?:done|eof|handler_stop)(?: end_error="(?:fatal|stop at 10|fatal at 50)")?(?: soft_errors=[0-9]+)?(?:, received=[0-9]+)? ')
    else:
        common.append(timestamp + r'Channel #(?:201|202|251|252|301|302) (?:pending video tasks: [12]|failed to update video async tasks: context deadline exceeded) ')
    return any(re.fullmatch(pattern, line) for pattern in common)


def execution(log, returncode, group):
    require(returncode == 0, 'logger_runtime_exit')
    starts, ends, pauses, continues = Counter(), {}, Counter(), Counter()
    package_starts, package_ends, output = 0, [], []
    for line in log.read_text().splitlines():
        require(bool(line.strip()), 'empty_logger_log_line')
        event = json.loads(line)
        require(isinstance(event, dict) and event.get('Package') == PREFIX + group['package'],
                'unexpected_logger_package_or_build_failure')
        action, name, text = event.get('Action'), event.get('Test'), event.get('Output', '')
        require(action in ('start', 'run', 'output', 'pause', 'cont', 'pass', 'fail'), 'unexpected_logger_action_or_skip')
        require(isinstance(text, str) and not re.search(r'(?m)^(?:panic:|fatal error:)|test timed out|\[build failed\]|\(cached\)', text),
                'logger_runtime_or_build_failure')
        if name:
            require(name in group['nodes'], 'unexpected_logger_test')
            if action == 'run':
                starts[name] += 1
            if action in ('pass', 'fail'):
                ends.setdefault(name, []).append(action)
            if action == 'pause':
                pauses[name] += 1
            if action == 'cont':
                continues[name] += 1
        else:
            package_starts += action == 'start'
            if action in ('pass', 'fail'):
                package_ends.append(action)
        if action == 'output':
            output.append(text)
    expected = Counter({name: 1 for name in group['nodes']})
    require(starts == expected and set(ends) == set(expected)
            and all(len(actions) == 1 for actions in ends.values()) and package_starts == 1,
            'missing_or_duplicate_logger_test')
    parallel = Counter({name: 1 for name in group['names']}) if group['id'] == 'stream' else Counter()
    require(pauses == parallel and continues == parallel, 'logger_test_parallelism_changed')
    plain = ''.join(output)
    require('WARNING: DATA RACE' not in plain, 'logger_data_race')
    require(all(allowed_output(line, group) for line in plain.splitlines()), 'unexpected_logger_output_or_assertion')
    require(package_ends == ['pass'] and all(actions == ['pass'] for actions in ends.values()), 'logger_clean_exit_mismatch')
    return {'nodes': {name: actions[0] for name, actions in sorted(ends.items())}, 'race_reports': 0,
            'races': [], 'business_assertions_failed': False}, plain


def argv(root, runtime, group):
    for key in ('module_cache', 'build_cache'):
        value = runtime.get(key)
        require(isinstance(value, str) and Path(value).is_absolute() and not re.search(r'[:,\n]', value), 'invalid_logger_cache_path')
    require(isinstance(runtime.get('uid'), int) and runtime['uid'] >= 0
            and isinstance(runtime.get('gid'), int) and runtime['gid'] >= 0, 'invalid_logger_uid')
    require(not re.search(r'[:,\n]', str(root)), 'invalid_logger_source_path')
    command = DOCKER + ['run', '--rm', '--pull=never', '--network', 'none', '--user', f"{runtime['uid']}:{runtime['gid']}",
                       '--cpus', '2', '-v', str(root) + ':/src:ro', '-v', runtime['module_cache'] + ':/go/pkg/mod:ro',
                       '-v', runtime['build_cache'] + ':/cache', '-w', '/src']
    for value in ('GOCACHE=/cache', 'GOWORK=off', 'GOTOOLCHAIN=local', 'GOENV=off', 'GOMAXPROCS=2',
                  'CGO_ENABLED=1', 'GOPROXY=off', 'GOSUMDB=off', 'GOFLAGS=-mod=readonly', 'CI=1', 'LOG_SQL_DSN='):
        command += ['-e', value]
    return command + [IMAGE, 'go', 'test', '-buildvcs=false', '-race', '-json', '-count=1', '-timeout=60s',
                      '-p=2', './' + group['package'], '-run', '^(' + '|'.join(group['names']) + ')$']


def verify_report(report, output, root, expected_source=None):
    execution_root = verified_race_source_root(report, root, expected_source)
    manifest, checksum = load_manifest(root)
    require(report.get('schema_version') == 1 and report.get('stage') == STAGE
            and report.get('manifest_sha256') == checksum, 'logger_manifest_mismatch')
    require(isinstance(report.get('source_before'), dict) and report['source_before'] == report.get('source_after'), 'logger_source_changed')
    if expected_source is not None:
        require(report['source_before'] == expected_source, 'logger_source_identity_mismatch')
    require(report.get('image') == IMAGE and report.get('error') is None, 'logger_execution_failed')
    runtime = report.get('runtime', {})
    image = regular_path(output, report.get('image_log'))
    require(digest(image) == report.get('image_log_sha256') and json.loads(image.read_text())[0]['Id'] == IMAGE,
            'logger_image_identity_mismatch')
    for name, expected in manifest['external_files'].items():
        require(digest(regular_path(Path(runtime['module_cache']), name)) == expected, 'logger_module_source_changed')
    suites = report.get('suites')
    require(isinstance(suites, list) and len(suites) == len(manifest['groups']), 'logger_suite_inventory_mismatch')
    for row, group in zip(suites, manifest['groups']):
        require(row.get('id') == group['id'] and row.get('command') == argv(execution_root, runtime, group)
                and row.get('timed_out') is False and row.get('error') is None, 'logger_command_changed_or_failed')
        log = regular_path(output, row.get('log'))
        require(digest(log) == row.get('log_sha256'), 'logger_log_hash_mismatch')
        observed, plain = execution(log, row.get('returncode'), group)
        raw = regular_path(output, row.get('plain_log'))
        require(digest(raw) == row.get('plain_log_sha256') and raw.read_bytes() == plain.encode('utf-8'), 'logger_plain_log_mismatch')
        require(row.get('observed') == observed, 'logger_observed_mismatch')
    require(report.get('success') is True and report.get('contracts_success') is True
            and report.get('exit_code') == 0
            and report.get('counts') == {'pass': 19}, 'logger_summary_mismatch')
    return {'stage': STAGE, 'manifest_sha256': checksum, 'cases': [name for group in manifest['groups'] for name in group['names']],
            'race_reports': 0, 'clean': True}


def run(root, output, supplied_env=None):
    from candidate import source_identity
    from diagnostics import command, environment
    root, output = root.resolve(), output.resolve()
    output.mkdir(parents=True, mode=0o700, exist_ok=False)
    manifest, checksum = load_manifest(root)
    source = source_identity(root)
    env, started = environment(output, supplied_env), time.time()
    caches = subprocess.run(['go', 'env', 'GOMODCACHE', 'GOCACHE'], cwd=root, env=env, check=True,
                            stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True).stdout.splitlines()
    require(len(caches) == 2 and Path(caches[0]).is_dir(), 'logger_caches_unavailable')
    Path(caches[1]).mkdir(parents=True, exist_ok=True)
    runtime = {'module_cache': caches[0], 'build_cache': caches[1], 'uid': os.getuid(), 'gid': os.getgid()}
    image_log = output / 'image.json'
    inspected = command(DOCKER + ['image', 'inspect', IMAGE], root, image_log, env, 30)
    require(inspected.returncode == 0 and not inspected.timed_out and inspected.error is None
            and json.loads(image_log.read_text())[0]['Id'] == IMAGE, 'logger_image_unavailable')
    report = {'schema_version': 1, 'stage': STAGE, 'manifest_sha256': checksum, 'source_root': str(root), 'source_before': source,
              'runtime': runtime, 'image': IMAGE, 'image_log': image_log.name, 'image_log_sha256': digest(image_log),
              'suites': [], 'success': False, 'contracts_success': False, 'exit_code': 1,
              'counts': {'fail': 1}, 'error': None, 'started_at': started}
    try:
        for group in manifest['groups']:
            log, plain = output / (group['id'] + '.jsonl'), output / (group['id'] + '.log')
            invocation = argv(root, runtime, group)
            result = command(invocation, root, log, env, 600)
            row = {'id': group['id'], 'command': invocation, 'returncode': result.returncode,
                   'timed_out': result.timed_out, 'error': result.error, 'log': log.name, 'log_sha256': digest(log)}
            report['suites'].append(row)
            try:
                text = ''.join(json.loads(line).get('Output', '') for line in log.read_text().splitlines())
            except (ValueError, TypeError, AttributeError):
                text = log.read_text()
            plain.write_text(text)
            row.update(plain_log=plain.name, plain_log_sha256=digest(plain))
            require(not result.timed_out and result.error is None, 'logger_command_failed')
            observed, _ = execution(log, result.returncode, group)
            row.update(observed=observed)
        report['source_after'] = source_identity(root)
        require(source == report['source_after'], 'logger_source_changed')
        report.update(success=True, contracts_success=True, exit_code=0, counts={'pass': 19})
        verify_report(report, output, root, source)
    except (InvalidEvidence, ValueError, TypeError, KeyError, IndexError) as error:
        report.update(success=False, contracts_success=False, exit_code=1, counts={'fail': 1},
                      error=str(error) if isinstance(error, InvalidEvidence) else 'invalid_logger_evidence')
    report.setdefault('source_after', source_identity(root))
    report['finished_at'] = time.time()
    path = output / 'report.json'
    with path.open('x') as stream:
        json.dump(report, stream, ensure_ascii=False, indent=2)
        stream.write('\n')
    return {**report, 'report_path': str(path), 'report_sha256': digest(path)}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--root', type=Path, default=Path(__file__).resolve().parents[2])
    parser.add_argument('--output', type=Path, required=True)
    args = parser.parse_args()
    report = run(args.root, args.output)
    print(json.dumps({key: report[key] for key in ('exit_code', 'counts', 'report_path')}, ensure_ascii=False))
    return report['exit_code']


if __name__ == '__main__':
    raise SystemExit(main())
