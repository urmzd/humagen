"""Check that the detector's thread count follows the container's CPU limit."""
from pathlib import Path
import tempfile
import unittest

from detector import cpu_threads


class CPUThreadsTest(unittest.TestCase):
    def threads(self, cpu_max):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "cpu.max"
            path.write_text(cpu_max)
            return cpu_threads(path)

    def test_whole_cpus_of_the_limit(self):
        self.assertEqual(self.threads("200000 100000\n"), 2)
        self.assertEqual(self.threads("400000 100000\n"), 4)
        self.assertEqual(self.threads("250000 100000\n"), 2)

    def test_at_least_one_thread(self):
        self.assertEqual(self.threads("50000 100000\n"), 1)

    def test_two_threads_without_a_limit(self):
        self.assertEqual(self.threads("max 100000\n"), 2)
        self.assertEqual(self.threads(""), 2)
        self.assertEqual(self.threads("400000 0\n"), 2)
        self.assertEqual(cpu_threads("/nonexistent/cpu.max"), 2)


if __name__ == "__main__":
    unittest.main()
