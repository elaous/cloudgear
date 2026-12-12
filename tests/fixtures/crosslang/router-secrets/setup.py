import os

import hooks  # noqa: F401
from core import billing, router
from internal.billing import billing as bill


@router.url("POST", "/charge", name="POST /charge")
def charge(event, context):
    key = billing.get("STRIPE_KEY")
    return bill.charge(key, os.environ["REGION_NAME"])


handler = router.lambda_handler()
