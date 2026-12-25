"""Commissioning policy exercised only in the isolated Navigator fixture."""

import math
from dataclasses import dataclass
from datetime import datetime


def limit_steps(value: float) -> int:
    """Represent a confirmed kW readback in 100 W steps, preserving the release code."""
    if (
        isinstance(value, bool)
        or not isinstance(value, (int, float))
        or not math.isfinite(value)
    ):
        raise ValueError("missing readback")
    if value == -1:
        return -10
    if not 0 <= value <= 50 or abs(value * 10 - round(value * 10)) > 0.001:
        raise ValueError("unsupported readback")
    return round(value * 10)


@dataclass
class LimitCheck:
    baseline: int | None = None
    owned: int | None = None
    blocked: bool = False

    def request(self, status: dict, readback: float, now: datetime) -> float | None:
        """Calculate a trial target only while the device and command are unambiguous."""
        if self.blocked:
            raise ValueError("manual intervention")
        if status.get("shadow") is not True or status.get("simulated") is not True:
            raise ValueError("not a lab observation")
        age = (now - datetime.fromisoformat(status["observed_at"])).total_seconds()
        if not 0 <= age < 5:
            raise ValueError("stale observation")
        current = limit_steps(readback)
        expected = self.owned if self.owned is not None else self.baseline
        if expected is not None and current != expected:
            self.blocked = True
            raise ValueError("manual intervention")
        cap = status["effective_cap_w"]
        if (
            status["state"] == "unlimited/controlled"
            and cap is None
            and not status["limit_active"]
        ):
            if self.owned is None:
                self.baseline = None
                return None
            return self.baseline / 10
        if status["state"] != "limited" or not status["limit_active"]:
            raise ValueError("no active trial")
        if status["comparison"] not in ("above", "within"):
            raise ValueError("awaiting current measurement")
        if status["deadline"] and datetime.fromisoformat(status["deadline"]) <= now:
            raise ValueError("expired command")
        if type(cap) is not int or not 0 <= cap <= 50000:
            raise ValueError("unsupported ceiling")
        # A stricter pre-existing limit must never be relaxed by the trial.
        baseline = current if self.baseline is None else self.baseline
        target = cap // 100
        if baseline >= 0:
            target = min(baseline, target)
        if target == current:
            return None
        if self.baseline is None:
            self.baseline = baseline
        return target / 10

    def confirm(self, requested: float, fresh: float) -> bool:
        """A successful service return alone cannot establish ownership."""
        if (
            self.blocked
            or self.baseline is None
            or limit_steps(requested) != limit_steps(fresh)
        ):
            return False
        self.owned = limit_steps(fresh)
        if self.owned == self.baseline:
            self.owned = self.baseline = None
        return True
