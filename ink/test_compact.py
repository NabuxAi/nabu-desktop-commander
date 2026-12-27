"""Exercise the macOS/Windows presentation with a virtual screen and no hardware."""

import os

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from PySide6.QtCore import Qt, QSettings, QRect, QSize, QPoint
from PySide6.QtGui import QFontDatabase, QImage
from PySide6.QtTest import QTest
from PySide6.QtWidgets import QApplication, QLabel, QMessageBox, QAbstractButton

from compact_voice import top_center
from nabu_ink import Toolbar
from resident import Resident
from commands import parse
from localized_commands import adapt, TERMS
import desktop_locale as loc
import models

app = QApplication.instance() or QApplication([])


class DesktopTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.prefs = QSettings(str(Path(tmp.name) / "user.ini"), QSettings.IniFormat)
        for mock in (
            patch.object(models, "CACHE", Path(tmp.name)),
            patch.object(loc, "DESKTOP", True),
            patch.object(loc, "LANG", "en"),
            patch.object(loc, "prefs", return_value=self.prefs),
        ):
            mock.start()
            self.addCleanup(mock.stop)
        self.addCleanup(app.setFont, app.font())
        self.addCleanup(app.setLayoutDirection, app.layoutDirection())
        loc.setup(app)
        self.r = Resident(Toolbar(), False)
        self.b = self.r.bar
        self.h = self.r.hud
        self.addCleanup(self.dispose)
        self.r.startup()
        app.processEvents()

    def dispose(self):
        self.r.quitting = True
        self.r.cleanup()
        self.b.session.keys.stop()
        self.b.close()
        for w in (self.h, self.r.panel, self.b, self.r.menu):
            w.hide()
            w.deleteLater()
        app.processEvents()

    def test_update_waits_for_idle_and_trials_without_prompt(self):
        import pilot_updates as updates
        from test_pilot_updates import make_package
        from update_ui import Updater

        for name in updates.FROZEN:
            (models.CACHE / name).write_bytes((updates.ROOT / name).read_bytes())
        store = updates.Store(models.CACHE)
        updater = Updater(self.r, store)
        self.r.updater = updater
        version = f"0.7.0-beta.{store.floor + 1}"
        updater.reply.put(("ok", make_package(version)))
        updater.finish()
        self.assertTrue(updater.apply.isActive())
        cloud = self.r.panel.cloud
        self.assertTrue(cloud.grant("test")["checks"])
        cloud.checks.setChecked(False)
        self.assertFalse(cloud.grant("test")["checks"])
        actions = [a.text() for a in self.h.make_menu().actions()]
        self.assertEqual(actions.count("App updates"), 1)
        self.assertIn(self.r.update_report_label(), actions)
        with patch.object(self.r, "quit") as quit_app:
            for obj, key, value in (
                (self.b.session, "busy", True),
                (self.h, "decoding", True),
                (self.h, "microphone_open", True),
                (cloud, "proc", object()),
                (self.h.media, "playing", Path("track.wav")),
                (self.h.media, "searching", True),
                (self.h.media, "audio_busy", True),
                (self.h.media, "shades", [object()]),
                (next(iter(self.b.boards.values())), "items", [object()]),
            ):
                with patch.object(obj, key, value):
                    updater.apply_when_idle()
                    quit_app.assert_not_called()
            from types import SimpleNamespace
            with patch.object(self.r.panel, "win_access", SimpleNamespace(proc=object())):
                updater.apply_when_idle()
                quit_app.assert_not_called()
            self.b.entry.setText("unsent")
            updater.apply_when_idle()
            quit_app.assert_not_called()
            self.b.entry.clear()
            updater.apply_when_idle()
            quit_app.assert_called_once()
        self.assertTrue(store.restart)
        self.assertTrue(store.choose())
        updater.confirm_launch()
        self.assertEqual(store.state["current"]["version"], version)

    def test_update_opt_out_cancels_pending(self):
        import pilot_updates as updates
        from test_pilot_updates import make_package
        from update_ui import Updater

        for name in updates.FROZEN:
            (models.CACHE / name).write_bytes((updates.ROOT / name).read_bytes())
        store = updates.Store(models.CACHE)
        updater = Updater(self.r, store)
        updater.reply.put(("ok", make_package(f"0.7.0-beta.{store.floor + 1}")))
        updater.finish()
        updater.toggle(False)
        with patch.object(self.r, "quit") as quit_app:
            updater.apply_when_idle()
            quit_app.assert_not_called()
        self.assertFalse(store.state["pending"])
        self.assertFalse(store.due(9999999999))

    def test_compact_consent_is_scoped_to_task_mode_and_visibility(self):
        s = self.b.session
        s.settings.update(allow_desktop_control=True, vision="fixture")
        with (
            patch.object(QMessageBox, "question", return_value=QMessageBox.Yes) as ask,
            patch.object(s, "next") as capture,
        ):
            for intent in (0, 1, 2):
                self.h.intent = intent
                self.h.dispatch("این فقط یک مکالمه است", spoken=True)
                self.assertFalse(self.h.in_pilot)
            ask.assert_not_called()
            capture.assert_not_called()
            for _ in range(2):
                self.h.dispatch("click", spoken=True)
                self.assertTrue(self.h.in_pilot)
                s.stop()
                self.h.task_done()
            self.assertEqual(ask.call_count, 1)
            self.assertEqual(capture.call_count, 2)
            self.h.intent = 1
            self.h.dispatch("guide here", spoken=True)
            self.assertEqual(ask.call_count, 2)
            self.r.park()
            self.assertFalse(s.screen_grants)
            self.assertFalse(s.screen_declined)

    def test_decline_does_not_repeat_or_capture(self):
        s = self.b.session
        s.settings.update(allow_desktop_control=True)
        with (
            patch.object(QMessageBox, "question", return_value=QMessageBox.No) as ask,
            patch.object(s, "next") as capture,
        ):
            for _ in range(3):
                self.h.dispatch("click", spoken=True)
            ask.assert_called_once()
            capture.assert_not_called()
            s.reset_screen_consent()
            self.h.dispatch("click", spoken=True)
            self.assertEqual(ask.call_count, 2)

    def test_resume_on_completion_and_abort_on_hide(self):
        h = self.h
        s = self.b.session
        s.settings.update(allow_desktop_control=True)
        with (
            patch.object(self.b.voice, "start_session") as start,
            patch.object(s, "next"),
            patch.object(QMessageBox, "question", return_value=QMessageBox.Yes),
        ):
            h.start()
            self.b.voice.active.emit()
            with patch.object(self.b.voice, "isRunning", return_value=True):
                h.dispatch("click", spoken=True)
            self.b.voice.finished.emit()
            self.assertTrue(h.in_pilot and h.resume_requested)
            h.task_done()
            QTest.qWait(275)
            self.assertEqual(start.call_count, 2)
            self.assertTrue(self.b.mic.isChecked())
            h.stop()
            self.b.voice.finished.emit()
            h.resume_requested = True
            h.task_done()
            self.r.park()
            QTest.qWait(260)
            self.assertEqual(start.call_count, 2)

    def test_toolbar_live_and_stop_on_lock(self):
        b = self.b
        self.r.open_mode(0)
        with (
            patch.object(b.voice, "start_session"),
            patch("pilot_modes.interactive", return_value=False),
        ):
            b.mic.click()
            b.voice.active.emit()
            self.assertIn("∞", b.timer_label.text())
            self.assertFalse(b.countdown.isActive())
            b.entry.setText("my draft")
            b.voice.phrase.emit("hello")
            self.assertEqual(b.entry.text(), "my draft")
            b.session.checked_at = 0
            b.session.poll()
            self.assertFalse(b.mic.isChecked())
            b.voice.finished.emit()

    def test_packs_and_language_selection(self):
        import tiny_languages as tl

        self.assertEqual(len(tl.CHOICE), 94)
        self.assertEqual(len(tl.PACKS), 38)
        self.assertEqual(set(tl.CHOICE), set(tl.LABELS))
        with patch.object(loc.sys, "platform", "win32"):
            for code in tl.LABELS:
                loc.set_tiny(code)
                self.assertEqual(loc.tiny_code(), code)
                self.assertEqual(loc.engine("whisper-tiny"), "tinyasr")
            loc.set_tiny("ar-Gulf")
            self.assertEqual(loc.speech_language(), "ar")
            self.assertEqual(loc.LANG, "en")
            self.h.make_menu().deleteLater()
            with self.assertRaises(ValueError):
                loc.set_tiny("unknown")
            loc.set_tiny("")
            self.assertEqual(loc.engine("vosk"), "whisper-tiny")

    def test_voice_chrome_never_routes_to_desktop(self):
        with (
            patch.object(self.h, "chrome_command") as chrome,
            patch.object(QMessageBox, "question") as ask,
        ):
            self.h.dispatch("کروم برو پایین", spoken=True)
            chrome.assert_called_once_with({"op": "down"})
            self.h.dispatch("Chrome, scroll up", spoken=True)
            chrome.assert_called_with({"op": "up"})
            ask.assert_not_called()
            self.assertFalse(self.h.in_pilot)

    def test_position_and_opt_in(self):
        h = self.h
        self.assertEqual(loc.LANG, "en")
        self.assertEqual(h.size(), QSize(76, 32))
        self.assertEqual(h.pos(), top_center(h.screen().availableGeometry(), h.size()))
        self.assertEqual(
            top_center(QRect(-1920, 30, 1920, 1010), h.size()), QPoint(-998, 38)
        )
        self.assertTrue(h.isVisible())
        self.assertFalse(
            self.r.panel.isVisible() or self.b.isVisible() or self.b.mic.isChecked()
        )
        self.assertFalse(h.findChildren(QLabel) or h.findChildren(QAbstractButton))
        self.assertFalse(h.auto_start())
        m = h.make_menu()
        next(a for a in m.actions() if a.text() == loc.label("auto")).trigger()
        self.assertTrue(h.auto_start())
        m.deleteLater()

    def test_windows_sound_and_one_session(self):
        with (
            patch("ready_cue.WINDOWS", True),
            patch.object(self.b.voice, "start_session") as start,
        ):
            self.h.change_language("fa")
            menu = self.h.make_menu()
            sound = next(
                item
                for item in menu.actions()
                if item.text() == loc.label("ready_sound")
            )
            self.assertTrue(sound.isChecked())
            sound.trigger()
            self.assertFalse(self.prefs.value("micReadySound", True, type=bool))
            menu.deleteLater()
            self.r.startup(listen_once=True)
            start.assert_called_once()
            self.assertFalse(self.h.auto_start())
            self.h.stop()
            self.b.voice.finished.emit()

    def test_cloud_open_never_activates_the_microphone(self):
        self.prefs.setValue("voiceOnOpen", True)
        self.r.away()
        self.r.panel.hide()
        with patch.object(self.b.voice, "start_session") as start:
            self.r.cloud_open()
            self.assertTrue(self.h.isVisible())
            self.assertFalse(self.b.mic.isChecked())
            self.r.cloud_open()
            start.assert_not_called()
        self.assertTrue(self.h.auto_start())

    def test_real_levels_and_stop(self):
        v = self.b.voice
        with patch.object(v, "start_session") as start, patch.object(v, "stop") as stop:
            QTest.mouseClick(self.h, Qt.LeftButton)
            start.assert_called_once()
            self.assertEqual(v.engine, "whisper-tiny")
            v.active.emit()
            self.assertEqual(self.h.phase, "listening")
            v.level.emit(0.62)
            self.assertAlmostEqual(self.h.samples[-1], 0.62)
            v.decoding.emit(True)
            self.assertEqual(self.h.phase, "thinking")
            v.decoding.emit(False)
            v.phrase.emit("draw a red circle")
            self.assertEqual(self.h.phase, "done")
            self.assertEqual(self.b.boards[app.primaryScreen()].items[-1][1], "red")
            QTest.mouseClick(self.h, Qt.LeftButton)
            stop.assert_called_once()
            v.finished.emit()
            self.assertFalse(self.h.microphone_open)

    def test_locale_cycle_and_persian_font(self):
        self.assertEqual(len(loc.LABELS), 14)
        for code in [*loc.LABELS, "fa", "en"]:
            self.h.change_language(code)
            app.processEvents()
            self.assertEqual(loc.LANG, code)
            self.assertEqual(
                self.r.panel.voice_btn.text().strip(), loc.tr("فرمان صوتی")
            )
            if code in ("ar", "fa"):
                self.assertEqual(app.layoutDirection(), Qt.RightToLeft)
                self.assertEqual(self.r.panel.cloud.layoutDirection(), Qt.RightToLeft)
                self.assertEqual(self.r.panel.hint.font().families()[0], "Vazirmatn")
                self.assertIn("Vazirmatn", QFontDatabase.families())
                for item in [self.r.panel.hint, self.b.entry, self.b.session.info]:
                    self.assertTrue(item.alignment() & Qt.AlignAbsolute)
                    self.assertTrue(item.alignment() & Qt.AlignRight)
                self.assertEqual(self.prefs.value("pilotLanguage"), code)
            else:
                self.assertEqual(app.layoutDirection(), Qt.LeftToRight)
                self.assertEqual(loc.engine("vosk"), "whisper-tiny")
        self.assertEqual(self.r.panel.home_btn.text().strip(), "Home")
        self.assertEqual(self.r.panel.hint.text(), loc.label("choose"))

    def test_control_requires_consent_and_confirmation(self):
        session = self.b.session
        self.h.dispatch("click")
        self.assertIsNone(session.pending)
        self.assertEqual(self.h.phase, "error")
        session.settings.update(allow_desktop_control=True)
        img = QImage(400, 250, QImage.Format_RGB32)
        img.fill(Qt.green)
        with (
            patch.object(QMessageBox, "question", return_value=QMessageBox.Yes),
            patch.object(session, "frame", return_value=img),
            patch.object(session, "apply") as act,
        ):
            self.h.dispatch("click")
            QTest.qWait(280)
            self.assertEqual(session.pending["action"], "click")
            self.assertEqual(self.h.phase, "approval")
            self.assertTrue(self.b.isVisible() and self.h.isVisible())
            QTest.mouseClick(self.h, Qt.LeftButton)
            self.assertIsNone(session.pending)
            act.assert_not_called()

    def test_guide_returns_to_indicator(self):
        self.r.open_voice(False, 1)
        img = QImage(400, 250, QImage.Format_RGB32)
        img.fill(Qt.green)
        with (
            patch.object(QMessageBox, "question", return_value=QMessageBox.Yes),
            patch.object(self.b.session, "frame", return_value=img),
        ):
            self.h.dispatch("click")
            QTest.qWait(280)
            self.assertTrue(self.h.isVisible())
            self.assertFalse(self.b.isVisible())
            self.assertEqual(self.h.phase, "done")
            self.assertIsNone(self.b.session.pending)

    def test_full_click_then_stop(self):
        s = self.b.session
        s.settings.update(allow_desktop_control=True, speed=250)
        img = QImage(400, 250, QImage.Format_RGB32)
        img.fill(Qt.green)
        with (
            patch.object(QMessageBox, "question", return_value=QMessageBox.Yes),
            patch.object(s, "frame", return_value=img),
            patch("pilot_ui.pilot", return_value={"applied": True}) as act,
        ):
            self.h.yolo(True, True)
            self.assertTrue(s.full)
            self.h.dispatch("click")
            QTest.qWait(1500)
            self.assertEqual(act.call_count, 1)
            self.assertEqual(act.call_args.args[0]["op"], "session")
            self.assertFalse(self.h.in_pilot)
            self.assertTrue(s.armed())
            self.h.dispatch("click")
            QTest.qWait(240)
            with patch("pilot_ui.shortcut_state", return_value=(True, False)):
                s.poll()
            QTest.qWait(750)
            self.assertFalse(s.armed())
            self.assertFalse(s.full)
            self.assertEqual(act.call_count, 1)

    def test_yolo_move_not_click_and_expiry(self):
        s = self.b.session
        s.settings.update(allow_desktop_control=True, speed=250)
        img = QImage(400, 250, QImage.Format_RGB32)
        img.fill(Qt.green)
        with (
            patch.object(QMessageBox, "question", return_value=QMessageBox.Yes),
            patch.object(s, "frame", return_value=img),
            patch("pilot_ui.pilot", return_value={"applied": True}) as act,
        ):
            self.h.yolo(True)
            self.h.dispatch("scroll down")
            QTest.qWait(1450)
            self.assertEqual(act.call_count, 1)
            self.assertEqual(act.call_args.args[0]["op"], "navigate")
            self.h.dispatch("click")
            QTest.qWait(350)
            self.assertEqual(s.pending["action"], "click")
            s.yolo_until = 1
            s.poll()
            self.assertFalse(s.armed())
            self.assertIsNone(s.pending)
            self.assertEqual(act.call_count, 1)

    def test_standby_local_wake_and_lock(self):
        with (
            patch.object(QMessageBox, "question", return_value=QMessageBox.Yes),
            patch.object(self.b.voice, "start_session") as start,
        ):
            self.h.listen_always(True)
            start.assert_called_once()
            self.b.voice.active.emit()
            self.assertFalse(self.b.countdown.isActive())
            board = self.b.boards[app.primaryScreen()]
            self.b.voice.phrase.emit("دایره قرمز")
            self.assertFalse(board.items)
            self.b.voice.phrase.emit("نابو، دایره قرمز")
            self.assertEqual(board.items[-1][1], "red")
            self.b.session.checked_at = 0
            with patch("pilot_modes.interactive", return_value=False):
                self.b.session.poll()
            self.assertFalse(self.h.standby)
            self.assertFalse(self.b.mic.isChecked())
            self.assertFalse(self.b.voice.continuous.is_set())

    def test_no_unattended_sensitive_or_shell(self):
        import pilot_modes as modes

        for task, a in [
            ("pay", dict(action="click")),
            ("حذف", dict(action="click")),
            ("example", dict(action="shell")),
            ("example", dict(action="key", keys=["enter"])),
        ]:
            self.assertFalse(modes.can_automate(a, True, task, ""))
        self.assertTrue(
            modes.can_automate(dict(action="type", text="سلام"), True, "type", "")
        )
        self.assertFalse(
            modes.can_automate(dict(action="type", text="سلام"), False, "type", "")
        )
        self.assertEqual(modes.wake_command("open calculator"), "")
        self.assertEqual(modes.wake_command("Nabu, open calculator"), "open calculator")
        self.assertEqual(modes.wake_command("توقف"), "stop")

    def test_bundled_speech_without_ui_switch(self):
        from tiny_windows import choose

        with (
            patch("desktop_locale.sys.platform", "win32"),
            patch("models.bundled_tiny", return_value=True),
        ):
            self.h.use_persian(True)
            self.assertEqual(loc.LANG, "en")
            self.assertEqual(loc.engine("vosk"), "tinyasr")
            self.assertEqual(loc.speech_language(), "fa")
            self.h.use_persian(False)
            self.assertEqual(loc.engine("vosk"), "whisper-tiny")
        self.assertEqual(choose("", "دایره قرمز"), "دایره قرمز")
        self.assertEqual(choose("نکش", "دایره قرمز"), "")
        self.assertEqual(choose("", "کلیک کن"), "")


class CommandTest(unittest.TestCase):
    def test_all_languages(self):
        for code, labels in loc.LABELS.items():
            self.assertEqual(set(labels), set(loc.LABELS["en"]))
            if code in TERMS:
                words = TERMS[code].split("|")
                self.assertEqual(adapt(words[0], code), "stop")
                self.assertEqual(adapt(words[3], code), "open calculator")
                cmd = parse(
                    adapt(words[7].split("/")[0] + " " + words[12].split("/")[0], code)
                )
            else:
                cmd = parse(
                    adapt("دایره قرمز" if code == "fa" else "Draw a red circle", code)
                )
            self.assertEqual((cmd.kind, cmd.color), ("circle", "red"), code)
        for lang, phrase in [
            ("en", "don't click"),
            ("fa", "کلیک نکن"),
            ("ar", "لا تفتح الحاسبة"),
            ("zh", "不要点击"),
            ("de", "nicht klicken"),
        ]:
            self.assertEqual(adapt(phrase, lang), "")
