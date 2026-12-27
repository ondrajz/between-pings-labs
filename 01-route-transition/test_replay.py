"""Regression tests for the published recording, independent of live results."""
import unittest
from pathlib import Path

from analyze import check_trial, replay


class PublishedRun(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.trials, cls.packets = replay(Path(__file__).parent / "example")

    def test_loss(self):
        for method, affected, lost in [("delete-add", 5, 9), ("replace", 0, 0)]:
            gaps = [t["missing"] for t in self.trials.values() if t["method"] == method]
            self.assertEqual((len(gaps), sum(map(bool, gaps)), sum(map(len, gaps))),
                             (30, affected, lost))
        _, a, b = self.packets[13]
        self.assertEqual((max(a), self.trials[13]["missing"], min(b)), (1997, [1998, 1999], 2000))

    def test_packet_2001(self):
        ingress, _, b = self.packets[18]
        call, = self.trials[18]["calls"]
        times = [ingress[2001], b[2001], call["end_ns"]]
        self.assertEqual([round((t - call["start_ns"]) / 1000) for t in times],
                         [-1635, 252, 315])

    def test_replacement_timing(self):
        rows = [t for t in self.trials.values() if t["method"] == "replace"]
        for field, count, runs in [("early", 29, 21), ("before_return", 5, 3)]:
            self.assertEqual(sum(t[field] for t in rows), count)
            self.assertEqual(sum(t[field] > 0 for t in rows), runs)
        self.assertEqual(sum(t["after_a"] for t in rows), 0)
        self.assertEqual(sum(t["after_b"] for t in rows), 59961)

    def test_bad_measurements(self):
        trial = self.trials[13]
        ingress, a, b = self.packets[13]
        with self.assertRaisesRegex(ValueError, "duplicate delivery"):
            check_trial(trial, ingress, a, {**b, 1997: a[1997]})
        with self.assertRaisesRegex(ValueError, "receiver counts"):
            check_trial(dict(trial, received=[0, 0]), ingress, a, b)
        with self.assertRaisesRegex(ValueError, "incomplete ingress"):
            check_trial(trial, {}, a, b)
