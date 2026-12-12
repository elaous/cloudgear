from cloudgear import functions

router = functions.Router("aws", artifact="build/absent.zip")


@router.url("GET", "/x", name="x")
def handler(event, context):
    return None
