---
paths:
  - "**/*_test.go"
  - "internal/testsupport/**"
  - "migrations/**"
---

# 테스트·DB·migration을 다룰 때

- 테스트 형식·위치·증거 등급: `docs/architecture/26-test-reference-docs.md`
- PostgreSQL 테스트는 `internal/testsupport/postgres`가 loopback `refinvest_integration`만 허용한다.
  `TRADING_REVIEW_TEST_DATABASE_URL`이 없으면 skip되며 그 범위는 "미실행"으로 보고한다. runtime URL과 섞지 않는다.
- migration: `engineering/DATABASE_HANDOVER.md`, `engineering/OWNER_QUERY_HANDOVER_REVIEW.md`.
  filename 장부와 Flyway checksum/history를 구분하고 baseline/repair/미기록 migration 재실행을 하지 않는다.
