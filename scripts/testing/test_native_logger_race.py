"""logger 独立验收拒绝未知竞争、普通失败以及被改写的执行证据。"""
import copy
import json
import os
from pathlib import Path
import shutil
import tempfile
import unittest

import native_logger_race as logger
from native_restored import InvalidEvidence, digest

SOURCE = Path(__file__).resolve().parents[2]


def prepare_fixture(root):
    manifest, _ = logger.load_manifest(SOURCE)
    files = {logger.MANIFEST, 'logger/logger.go', *manifest['local_fixture_files']}
    for key in (*manifest['fixture_functions'], *manifest['local_fixture_functions'], *manifest['current_functions']):
        files.add(key.split(':')[0])
    for name in files:
        target = root / name
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(SOURCE / name, target)
    cache = root / 'module-cache'
    for name in manifest['external_files']:
        target = cache / name
        target.parent.mkdir(parents=True, exist_ok=True)
        module_cache = Path(os.environ.get('GOMODCACHE', str(Path(os.environ.get('GOPATH', str(Path.home() / 'go'))) / 'pkg/mod')))
        shutil.copyfile(module_cache / name, target)
    return manifest


def synthetic_events(group):
    package, events = logger.PREFIX + group['package'], []
    def event(action, name=None, output=None):
        item = {'Action': action, 'Package': package}
        if name is not None:
            item['Test'] = name
        if output is not None:
            item['Output'] = output
        events.append(item)
    event('start')
    for name in group['nodes']:
        event('run', name)
        event('output', name, '=== RUN   ' + name + '\n')
        if group['id'] == 'stream' and name in group['names']:
            event('pause', name)
            event('cont', name)
        event('output', name, f'--- PASS: {name} (0.01s)\n')
        event('pass', name)
    event('output', output='PASS\n')
    event('output', output='ok  \t' + package + '\t0.100s\n')
    event('pass')
    return events


def minimal_report(root, output):
    """供发布校验器的隔离单元夹具使用；这不代表真实测试证据。"""
    manifest, checksum = logger.load_manifest(root)
    output.mkdir(parents=True, exist_ok=True)
    image = output / 'image.json'
    image.write_text(json.dumps([{'Id': logger.IMAGE}]))
    runtime = {'module_cache': str(root / 'module-cache'), 'build_cache': str(root / 'build-cache'), 'uid': 1000, 'gid': 1000}
    report = {'schema_version': 1, 'stage': logger.STAGE, 'manifest_sha256': checksum, 'image': logger.IMAGE,
              'source_root': str(root.resolve()), 'source_before': {'fixture': True}, 'source_after': {'fixture': True}, 'runtime': runtime,
              'image_log': image.name, 'image_log_sha256': digest(image), 'suites': [], 'error': None,
              'success': True, 'contracts_success': True, 'exit_code': 0,
              'counts': {'pass': 19}}
    for group in manifest['groups']:
        path = output / (group['id'] + '.jsonl')
        path.write_text('\n'.join(json.dumps(row) for row in synthetic_events(group)) + '\n')
        observed, text = logger.execution(path, 0, group)
        plain = output / (group['id'] + '.log')
        plain.write_text(text)
        report['suites'].append({'id': group['id'], 'command': logger.argv(root, runtime, group),
                                'returncode': 0, 'timed_out': False, 'error': None,
                                'log': path.name, 'log_sha256': digest(path), 'plain_log': plain.name,
                                'plain_log_sha256': digest(plain), 'observed': observed})
    return report


class LoggerRaceTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.manifest = prepare_fixture(self.root)
        self.output = self.root / 'out'
        self.output.mkdir()

    def test_clean_requires_all_cases(self):
        report = minimal_report(self.root, self.output)
        result = logger.verify_report(report, self.output, self.root, {'fixture': True})
        self.assertTrue(result['clean'])
        self.assertEqual(result['race_reports'], 0)
        self.assertEqual(len(result['cases']), 19)

    def test_any_race_blocks_even_when_the_exit_code_is_zero(self):
        for group in self.manifest['groups']:
            events = synthetic_events(group)
            events.insert(1, {'Action': 'output', 'Package': logger.PREFIX + group['package'],
                              'Output': '==================\nWARNING: DATA RACE\n==================\n'})
            path = self.output / 'race.jsonl'
            path.write_text('\n'.join(json.dumps(row) for row in events))
            with self.subTest(group=group['id']), self.assertRaisesRegex(InvalidEvidence, 'logger_data_race'):
                logger.execution(path, 0, group)

    def test_frozen_manifest_and_source_hashes_are_required(self):
        for name in (logger.MANIFEST, 'logger/logger.go', 'service/task_polling_test.go', 'relay/helper/stream_scanner.go'):
            path = self.root / name
            original = path.read_bytes()
            with self.subTest(name=name):
                path.write_bytes(original.replace(b'logger.LogInfo(c, common.LogText("stream ended:', b'logger.LogWarn(c, common.LogText("stream ended:', 1) if name == 'relay/helper/stream_scanner.go' else original + b'\n// changed\n')
                with self.assertRaises(InvalidEvidence):
                    logger.load_manifest(self.root)
                path.write_bytes(original)

    def test_body_change_with_original_line_still_present_is_rejected(self):
        path = self.root / 'service/task_billing_test.go'
        path.write_text(path.read_text().replace('func TestMain(m *testing.M) {', 'func TestMain(m *testing.M) {\n\tprintln("changed")'))
        with self.assertRaises(InvalidEvidence):
            logger.load_manifest(self.root)

    def test_command_and_report_identity_are_not_trusted(self):
        report = minimal_report(self.root, self.output)
        mutations = [lambda r: r['suites'][0]['command'].append('-parallel=1'),
                     lambda r: r['suites'][0]['command'].__setitem__(r['suites'][0]['command'].index('none'), 'host'),
                     lambda r: r.__setitem__('manifest_sha256', '0' * 64),
                     lambda r: r.__setitem__('source_after', {}),
                     lambda r: r.__setitem__('success', False),
                     lambda r: r['suites'][0].__setitem__('timed_out', True),
                     lambda r: r['suites'][0].__setitem__('returncode', 1),
                     lambda r: r['suites'].pop()]
        for mutation in mutations:
            altered = copy.deepcopy(report)
            mutation(altered)
            with self.subTest(mutation=mutation), self.assertRaises(InvalidEvidence):
                logger.verify_report(altered, self.output, self.root)
        with self.assertRaises(InvalidEvidence):
            logger.verify_report(report, self.output, self.root, {'different': True})

    def test_test_nodes_skips_and_normal_assertions_cannot_be_hidden(self):
        group = self.manifest['groups'][0]
        base = synthetic_events(group)
        mutations = [lambda rows: rows.clear(),
                     lambda rows: rows.pop(1),
                     lambda rows: rows.insert(1, {'Action': 'skip', 'Package': logger.PREFIX + group['package'], 'Test': group['names'][0]}),
                     lambda rows: rows.insert(1, {'Action': 'output', 'Package': logger.PREFIX + group['package'], 'Test': group['names'][0], 'Output': '    test.go:10: wrong amount\n'}),
                     lambda rows: rows.insert(1, {'Action': 'output', 'Package': logger.PREFIX + group['package'], 'Output': 'panic: hidden\n'}),
                     lambda rows: rows.insert(1, {'Action': 'output', 'Package': logger.PREFIX + group['package'], 'Output': '(cached)\n'}),
                     lambda rows: rows.__setitem__(3, {'Action': 'output', 'Package': logger.PREFIX + group['package'], 'Output': 'PASS\n'})]
        for mutation in mutations:
            rows = copy.deepcopy(base)
            mutation(rows)
            path = self.output / 'altered.jsonl'
            path.write_text('\n'.join(json.dumps(row) for row in rows))
            with self.subTest(mutation=mutation), self.assertRaises((InvalidEvidence, ValueError)):
                logger.execution(path, 0, group)

    def test_original_module_source_and_raw_log_are_verified(self):
        report = minimal_report(self.root, self.output)
        row = report['suites'][0]
        (self.output / row['log']).write_text('')
        with self.assertRaises(InvalidEvidence):
            logger.verify_report(report, self.output, self.root)
        report = minimal_report(self.root, self.output)
        path = self.root / 'module-cache' / next(iter(self.manifest['external_files']))
        path.write_text(path.read_text() + '\n//changed\n')
        with self.assertRaises(InvalidEvidence):
            logger.verify_report(report, self.output, self.root)


if __name__ == '__main__':
    unittest.main()
