import os

from core import router, store

WEBHOOK_NAME = "WEBHOOK_SECRET"


@router.url("POST", "/webhook", name="POST /webhook")
def webhook(event, context):
    staging = store.path("/crosslang/staging")
    secret = staging.get(WEBHOOK_NAME)
    if os.environ.get("WEBHOOK_DEBUG") is not None:
        return secret
    return None
