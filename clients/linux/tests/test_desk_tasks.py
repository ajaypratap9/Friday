"""Exercise the task tab's decisions without constructing GTK widgets."""
from pathlib import Path
import sys
import unittest
from unittest.mock import Mock

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "scripts"))
import gi
gi.require_version("Gtk", "4.0")
from desk_tasks import Tasks


class TaskPanel(unittest.TestCase):
    def setUp(self):
        self.tab = tab = Tasks.__new__(Tasks)
        tab.panel = Mock()
        tab.panel.pages.get_visible_child_name.return_value = "tasks"
        tab.panel.screens.personal.return_value = True
        tab.panel.presenting.get_active.return_value = False
        tab.panel.controller.locked = False
        tab.panel.screens.layout.revision = tab.revision = 7
        tab.token = "fresh"
        tab.scope = {"thread_id": "test", "project": "test"}
        tab.choice, tab.note, tab.width, tab.details = Mock(), Mock(), Mock(), Mock()
        tab.width.get_value_as_int.return_value = 390
        tab.choice.get_selected.return_value = 0
        tab.request, tab.revoke = Mock(), Mock()
        tab.serial = 0
        tab.items = [dict(state="waiting_approval", cursor=35, task_id="example", generation=2)]

    def test_stale_layout_clears_selection_and_drops_reply(self):
        self.tab.panel.screens.layout.revision += 1
        self.tab.tick()
        self.tab.revoke.assert_called_once()
        self.assertFalse(self.tab.items)
        self.assertFalse(self.tab.token)
        self.tab.repeat()
        self.tab.request.assert_not_called()

    def test_manual_review_cannot_be_skipped(self):
        self.tab.items[0].update(state="uncertain", pending="click")
        self.tab.resume()
        self.tab.request.assert_not_called()
        self.tab.items[0].update(state="waiting_approval", pending="")
        self.tab.resume()
        path, body, _ = self.tab.request.call_args.args
        self.assertEqual(path, "/v1/tasks/example/resume")
        self.assertEqual(body, dict(op="resume", index=35, generation=2))

    def test_repeat_bound_to_selected_context(self):
        self.tab.repeat()
        _, body, _ = self.tab.request.call_args.args
        self.assertEqual(body["selection_token"], "fresh")
        self.assertEqual(body["thread_id"], "test")
        self.assertIn("390", body["prompt"])
