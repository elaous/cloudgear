from cloudgear import functions

router = functions.Router("gcp", artifact="build/src.zip", function_name="api", runtime="python3.12", handler="api_handler")

@router.url("GET", "/health", name="GET /health", public=True)
def health(event, context):
    return {"status": "ok"}


api_handler = router.gcp_handler()
