"""Reversible UI selections. A preset is never a device capability or a stored grant."""


class SessionSelection:
    def __init__(self):
        self._before = ()

    @property
    def active(self):
        return bool(self._before)

    def select(self, boxes):
        if self.active:
            return
        self._before = tuple((box, box.isChecked()) for box in boxes if box is not None)
        for box, _ in self._before:
            box.setChecked(True)

    def restore(self):
        previous, self._before = self._before, ()
        for box, checked in previous:
            box.setChecked(checked)


def cloud_choices(panel):
    # Keep credentials, SSH/deploy, local desktop input and file targets separate.
    return (
        panel.web, panel.draw, panel.checks,
        panel.media if panel.media_receiver and not panel.media.isHidden() else None,
        panel.brightness, panel.display_off, panel.downloads,
    )
