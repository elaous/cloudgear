import os

from cloudgear import functions

router = functions.Router("aws", artifact="build/python/app.zip")


@router.url("GET", "/" + os.environ["PATH_PART"], name="x")
def handler(event, context):
    return None
