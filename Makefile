TEST_COMPOSE := docker compose -f docker-compose.test.yml

.PHONY: test
test: ## Check the frontend, then the backend against real servers. Needs only Docker.
	$(TEST_COMPOSE) run --build --rm frontend-tests && $(TEST_COMPOSE) run --rm tests && $(TEST_COMPOSE) down -v || ($(TEST_COMPOSE) down -v && exit 1)
