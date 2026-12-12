from cloudgear import BlobStore, functions

router = functions.Router("aws", artifact="build/python/app.zip")

uploads = BlobStore("aws", "s3://crosslang-uploads", path="incoming")


@router.url("GET", "/files", name="GET /files")
def list_files(event, context):
    return uploads.list("")


@router.url("PUT", "/files", name="PUT /files")
def save_file(event, context):
    uploads.put("latest.txt", "ok", content_type="text/plain")


handler = router.lambda_handler()
