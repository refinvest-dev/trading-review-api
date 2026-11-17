# Book metadata 정책 채택 연결과 후속 구현 범위

> **후속 구현(2026-11-17):** [Book metadata 검증](BOOK_METADATA_VERIFICATION.md)에 Domain/GetBook 정합화·ListBooks/SQL/snapshot/취소·생성/replay 보존의 실제 격리 결과를 기록했다. 아래 미구현/source 관측은 정책 연결 당시 기록이며 HTTP·Core consumer·운영은 별도다.

검토일: 2026-11-17. Context [ADR-083/정책 정본](https://github.com/refinvest-dev/context/blob/7d8b91d91b0a53c7a92fa46b1b2f6e5c7af97cd5/docs/TRADING_REVIEW_BOOK_METADATA_POLICY.md)의
GetBook·ListBooks metadata 범위가 사용자와의 권고안 논의 후 진행 지시에 따라 채택됐다.
이 문서는 정책/설계 상태를 연결하며 Domain·Application·Reader·runtime/SQL·HTTP를 변경하거나 새 업무 검증을 실행하지 않았다.

## 채택과 비대상

- 같은 owner·유효 Account→Book 관계·현재 삭제 Guard 아래 ACTIVE/ARCHIVED parent×Book 네 조합의 metadata Get/List를 허용한다.
- 삭제 parent는 오류, 삭제 Book은 단건 차단·목록/total 제외다. parent 오류와 정상 []를 구분한다.
- 신규 CreateBook·생성 replay의 ACTIVE 요구, 원 key/fingerprint/mapping·오류 의미는 유지한다.
- metadata를 읽을 수 있어도 같은 Book의 과거 생성 replay는 거절될 수 있다. 이 차이를 consumer/후속 replay 정책에 명시한다.
- grant/Artifact·Ledger/Analysis 결과 접근·Import/실행·삭제/control·Archive API는 결정하지 않았다.
- ADR-074/075 전체·P01 replay/삭제·P02~04 인증/wire/필드·pointer 후보는 여전히 별도다.

기존 archive DRAFT/선택 대기 기록을 현재 metadata 범위의 재승인 요구로 사용하지 않는다.
정책 채택·문서 merge/기존 CI·업무 구현/운영 수용은 서로 다르다.

## Source와 현재 코드

| 범위 | 확인한 상태 |
|---|---|
| Context | 고정 `7d8b91d91b0a53c7a92fa46b1b2f6e5c7af97cd5`의 ADR-083과 [P01 연결](https://github.com/refinvest-dev/context/blob/7d8b91d91b0a53c7a92fa46b1b2f6e5c7af97cd5/docs/TRADING_REVIEW_ACCOUNT_BOOK_API_DESIGN_DRAFT.md). 다른 후보 전체를 채택한 것이 아님 |
| Go | 기준 `d9c7a538111fc3974852e84134573749bd69da0b`(Go #87 병합). Book.Scope.RequireRead는 아직 archive를 보류하고 ListBooks는 없다. 이번 문서 변경으로 그 코드 동작을 바꾸지 않음 |
| Core | `f7fe434a8d65d0d826d9750da0272cb04f8189a5`의 GetBook은 ACTIVE parent/Book만 허용, 목록은 ARCHIVED parent 통과·ACTIVE child만 포함. Core JVM/HTTP/consumer 실행은 하지 않음 |
| 문서 | [ListBooks 범위](../docs/design/book-list-implementation.md)·[Use Case](../docs/design/account-book-usecases/books.md)·[판정표](../docs/design/account-book-decisions.md)에서 채택된 metadata와 기존 동작·미결/미구현을 구분 |

## 다음 격리 구현 단위

1. metadata Guard/GetBook을 채택 read matrix에 정합화한다. owner·관계·MVP·유효 lifecycle/generation·parent/Book tombstone 검사를 유지한다.
2. 작은 ListBooks Query/Result·BookListReader와 필수 authority 주입/Tx-bound 조립을 추가한다. 기존 ownerquery 패키지·Scope.ReadRows 기반을 재사용한다.
3. parent/삭제 proof·items·total을 한 statement snapshot으로 반환하고 빈 page·큰 ID·정렬/중복·손상·취소/자원 수명을 검증한다.
4. 네 조합 단건/목록·삭제/foreign·parent/child 동시 변경·Tx 실패와 기존 Account 조회/생성·Book 생성/replay 회귀를 실제 PostgreSQL에서 실행한다.
5. 실행 증거/미실행을 기록한다. HTTP·실제 권위·Core relay/consumer·성능/운영 인계를 완료로 확대하지 않는다.

이번 정책/문서 연결이 새 public 필드·endpoint·profile·Archive command·migration을 추가하는 근거는 아니다.
생성 경로를 일반 metadata read Guard로 바꿔 archive에 새 쓰기를 허용하지 않는다.

## 실제 검사와 남은 검증

Context Markdown 회귀 3개·Analytics/로컬 링크·Owner Query·Account/Book 정적 계약 검사를 통과했다.
문서 상대 링크/anchor·고정 source·공백·허용 diff·사용자/환경 파일 보존을 검사하고, 고정 Context commit의 read-only 전파 계획을 확인했다.
Core snapshot·Compute/Web/integration contract snapshot은 직접 apply하지 않았다. 병합 후 자동 전파 PR·실제 sync는 별도로 확인한다.

새 archive read matrix·ListBooks SQL/경합·Core/Go HTTP·JWT/Member 권위·consumer·전체 writer·운영 인계·성능·복구는 미실행이다.
기존 Go CI 통과를 새 업무 수용 증거로 삼지 않는다. 기존 기술/생성·Account 목록 검증 기록과 이번 정책 검토의 범위를 구분한다.
