"""Persian drawing requests can be checked without a microphone or GUI."""

import unittest

from commands import Command, parse
from localized_commands import adapt


class PersianCommands(unittest.TestCase):
    def test_negated_drawing(self):
        for phrase in (
            "نمی‌خوام دایره بکشی",
            "نمی خواهم مربع رسم کنی",
            "نمی‌خواهم فلش بکشی",
            "نمیخوام قلب بکشی",
        ):
            with self.subTest(phrase=phrase):
                self.assertIsNone(parse(phrase))

    def test_negated_voice_input(self):
        for phrase in ("نمی‌خوام دایره بکشی", "نمی خواهم مربع رسم کنی", "نمیخواهم فلش بکشی"):
            with self.subTest(phrase=phrase):
                self.assertEqual(adapt(phrase, "fa"), "")

    def test_affirmative_and_literal_text(self):
        self.assertEqual(parse(adapt("می‌خوام دایره قرمز بکشی", "fa")), Command("circle", "red"))
        literal = "بنویس نمی‌خوام دایره بکشی"
        self.assertEqual(adapt(literal, "fa"), literal)
