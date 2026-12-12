from cloudgear import functions

router = functions.Router("aws", artifact="build/python/app.zip")

router.url("GET", "/x", missing_handler)
