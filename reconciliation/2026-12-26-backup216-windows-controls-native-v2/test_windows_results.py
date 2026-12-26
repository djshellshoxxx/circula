import json
from pathlib import Path
import unittest
from windows_results import validate, PACKAGE

PROFILE = json.loads(Path(__file__).with_name('windows-profile.json').read_text())


def positive():
    result = [{'Package': PACKAGE, 'Action': 'start'}]
    for root in PROFILE['selected_roots']:
        result.append({'Package': PACKAGE, 'Action': 'run', 'Test': root})
        for sub in PROFILE['required_subtests']:
            if sub.startswith(root + '/'):
                result.extend([{'Package': PACKAGE, 'Action': 'run', 'Test': sub},
                               {'Package': PACKAGE, 'Action': 'pass', 'Test': sub}])
        result.append({'Package': PACKAGE, 'Action': 'pass', 'Test': root})
    return result + [{'Package': PACKAGE, 'Action': 'pass'}]


class Results(unittest.TestCase):
    def check(self, events):
        return validate(events, PROFILE['selected_roots'], PROFILE['required_subtests'])

    def test_positive_synthetic(self):
        self.assertEqual(self.check(positive())['sub_pass'], 4)

    def test_rejections(self):
        good = positive()
        sub = PROFILE['required_subtests'][0]
        mutations = {'missing_start': good[1:], 'missing_package': good[:-1],
                     'missing_sub': [e for e in good if e.get('Test') != sub],
                     'duplicate_result': good[:-1] + [good[-2], good[-1]],
                     'after_package': good + [good[1]],
                     'skip': good[:-1] + [{'Package': PACKAGE, 'Action': 'skip'}],
                     'fail': good[:-1] + [{'Package': PACKAGE, 'Action': 'fail'}],
                     'premature_package': [good[0], good[-1]] + good[1:-1]}
        for label, stream in mutations.items():
            with self.subTest(label=label), self.assertRaises(ValueError):
                self.check(stream)


if __name__ == '__main__':
    unittest.main()
