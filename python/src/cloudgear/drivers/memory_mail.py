from __future__ import annotations

from ..mail import Message

_sent: list[tuple[str, Message]] = []


def memory_mail() -> list[tuple[str, Message]]:
    return list(_sent)


def reset_memory_mail() -> None:
    _sent.clear()


class MemoryMailDriver:
    def send(self, message: Message) -> str:
        message_id = f"memory-{len(_sent) + 1}"
        _sent.append((message_id, message))
        return message_id
