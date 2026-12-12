from cloudgear import functions

NIGHTLY = "0 3 * * *"

router = functions.Router("aws", artifact="build/python/app.zip")


@router.url("POST", "/jobs/sync", name="sync", schedule=[("*/15 * * * *", {"job": "sync"}), NIGHTLY], on="order.created")
def sync(event, context):
    return event


handler = router.lambda_handler()
