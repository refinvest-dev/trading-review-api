---
paths:
  - "**/*.go"
---

# Go 코드를 다룰 때의 읽기 지도

규칙 본문은 아래 문서에 있다(AGENTS.md의 읽기 순서 3~7). 변경과 관련된 절만 읽고 여기에 규칙을 복제하지 않는다.

- 설계·형식·배치: `docs/architecture/11-go-design.md`, `21-coding-conventions.md`, `22-package-organization.md`, 예제 `07-recipes.md`
- 의존·조립: `docs/architecture/10-dependency-rules.md`, `docs/adr/0004-explicit-module-composition.md`, `docs/adr/0008-feature-packages-within-a-module.md`, `docs/architecture/09-composition.md`
- Tx: `docs/adr/0001-transaction-bound-capabilities.md`, 21번의 "Application의 Tx 이름과 읽기 단위"
- 저장 Port: `docs/architecture/23-reader-store-contracts.md` / 오류 24번 / 시간·NULL 25번 / 테스트 26번
- 기능별 범위: 해당 기능의 `engineering/*_VERIFICATION.md`와 `docs/design/` 카드
- 편집 후: `/verify-change`(gofmt·vet·build·`internal/architecture` import-boundary·관련 테스트)
