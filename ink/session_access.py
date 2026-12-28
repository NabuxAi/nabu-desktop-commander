"""Reversible UI selections. A preset is never a device capability or a stored grant."""

def link_report(data, device):
    """An old gateway can report a live agent without reporting its checks."""
    if not isinstance(data, dict):
        raise ValueError("invalid link status")
    if data.get("linked") is False:
        return "unlinked", device, None
    if data.get("linked") is not True or type(data.get("online")) is not bool:
        raise ValueError("invalid link status")
    if not data["online"]:
        return "offline", device, None
    checks = data.get("diagnostic")
    return "online", device, checks if type(checks) is bool else None


def next_probe(remaining, *, pairing, busy):
    """One tick per second. Never overlap probes or repeat a connect request."""
    if pairing or busy:
        return remaining, False
    if remaining > 1:
        return remaining - 1, False
    return 15, True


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
