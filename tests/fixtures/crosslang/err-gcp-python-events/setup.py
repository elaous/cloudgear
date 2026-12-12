from cloudgear import functions

router = functions.Router("gcp", artifact="build/src.zip")

@router.url("GET", "/health", name="GET /health", public=True, on="order.created")
def health(event, context):
    return {"status": "ok"}


handler = router.gcp_handler()
