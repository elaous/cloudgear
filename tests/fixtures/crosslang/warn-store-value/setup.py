from cloudgear import BlobStore, functions

router = functions.Router("aws", artifact="build/python/app.zip")

assets = BlobStore("aws", "s3://crosslang-assets")


@router.url("GET", "/asset", name="GET /asset")
def asset(event, context):
    return serve(assets)


def serve(store):
    return store.name


handler = router.lambda_handler()
