from cloudgear import functions

router = functions.Router("aws", artifact="build/python/app.zip", authenticate=lambda request: None)


@router.url("GET", "/x", name="x")
def handler(event, context):
    return None
