---
name: verify-change
description: Trading Review Go 저장소의 변경을 마무리하거나 커밋·PR 전에 CI와 같은 Go 검사(gofmt·build·vet·import-boundary·테스트)와 문서 링크 검사를 실행하고 통과·실패·미실행을 구분해 보고한다.
---

# 변경 검증

AGENTS.md "작업 완료"의 실행 절차다. CI 정본은 `.github/workflows/transaction-spike.yml`과
`.github/workflows/import-pin-supply.yml`이며, 이 문서와 다르면 workflow를 따른다.

## 1. 범위 확인

```sh
git status --short
git diff --stat main...HEAD
```

변경 파일로 아래 단계 중 필요한 것을 고른다. 고르지 않은 단계는 보고에 "미실행(해당 없음)"으로 적는다.

## 2. Go 변경

```sh
gofmt -l cmd internal experiments          # 출력이 없어야 한다
go build ./cmd/...
go vet ./...
go test -count=1 -timeout=90s ./internal/architecture   # import-boundary·조립 규칙
go test -count=1 -timeout=5m ./...                       # 또는 변경 package로 좁힌다
```

- `go.mod`/`go.sum`이 바뀌었으면 `go mod tidy` 뒤 `git diff --exit-code -- go.mod go.sum`.
- PostgreSQL 테스트는 `TRADING_REVIEW_TEST_DATABASE_URL`이 loopback `refinvest_integration`일 때만 실행된다.
  없으면 skip되므로 해당 package를 "미실행(DB 없음)"으로 보고한다. 사용자 데이터 DB를 지정하지 않는다.
- CI는 Linux에서 `-race`와 `TRADING_REVIEW_REQUIRE_DB=1`을 쓴다. 로컬에서 재현하지 못한 부분은 그 사실을 적는다.

## 3. 문서 변경

```sh
python -B scripts/check-doc-links.py --changed   # 전체 검사는 인수 없이 실행
```

출력의 `links_checked`·`anchors_checked`·`broken` 수를 보고에 그대로 쓴다.
제품 정본 충돌은 스크립트가 확인하지 않으므로 `../../context`의 해당 문서와 직접 대조한다.

## 4. Import pin 공급 계약 변경

`scripts/*import-pin*`, `scripts/testdata/` 또는 공급 schema가 바뀌었으면:

```sh
python -m pip install -r scripts/requirements-import-pin-supply.txt   # 필요 시
python -B scripts/verify-import-pin-supply.py
python -B scripts/test-import-pin-supply.py
```

## 5. 보고

명령마다 통과·실패(핵심 출력)·미실행(이유)을 구분한다. 실행하지 않은 명령이나 존재하지 않는 테스트를
통과로 쓰지 않는다. 격리 테스트 통과를 실제 업무/운영 수용으로 표현하지 않는다(26번 문서).
