from cloudgear import functions

router = functions.Router("gcp", artifact="build/src.zip", handler="main.handler")

@router.url("GET", "/health", name="GET /health", public=True)
def health(event, context):
    return {"status": "ok"}


handler = router.gcp_handler()
