from cloudgear import functions

router = functions.Router("gcp", artifact="build/src.zip")

@router.url("GET", "/health", name="GET /health", public=True, schedule="0 3 * * *")
def health(event, context):
    return {"status": "ok"}


handler = router.gcp_handler()

router.foreign("post", "/hook", zip="./hook.zip")
