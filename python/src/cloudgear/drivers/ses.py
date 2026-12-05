from __future__ import annotations

from typing import Any

from ..mail import Message


def _content(data: str) -> dict[str, str]:
    return {"Data": data, "Charset": "UTF-8"}


class SesMailDriver:
    def __init__(self, region: str | None = None, client: Any = None) -> None:
        if client is None:
            import boto3

            client = boto3.client("sesv2", **({"region_name": region} if region else {}))
        self._client = client

    def send(self, message: Message) -> str:
        destination: dict[str, Any] = {"ToAddresses": message.to}
        if message.cc:
            destination["CcAddresses"] = message.cc
        if message.bcc:
            destination["BccAddresses"] = message.bcc
        body: dict[str, Any] = {}
        if message.text is not None:
            body["Text"] = _content(message.text)
        if message.html is not None:
            body["Html"] = _content(message.html)
        args: dict[str, Any] = {
            "FromEmailAddress": message.sender,
            "Destination": destination,
            "Content": {"Simple": {"Subject": _content(message.subject), "Body": body}},
        }
        if message.reply_to:
            args["ReplyToAddresses"] = message.reply_to
        if message.tags:
            args["EmailTags"] = [{"Name": n, "Value": v} for n, v in message.tags.items()]
        if message.configuration_set:
            args["ConfigurationSetName"] = message.configuration_set
        message_id = self._client.send_email(**args).get("MessageId")
        if not message_id:
            raise RuntimeError(f"SES accepted the message to {', '.join(message.to)} but returned no message id")
        return message_id
