.PHONY: help check

help:
	@printf '%s\n' 'make help  Show available commands.' \
		'make check Validate links, fixtures and module metadata.'

check:
	python3 scripts/check-docs.py
	go -C modules/operator mod edit -json
