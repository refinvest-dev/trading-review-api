# 계층별 Go 구현 예제 안내

이 문서는 코드 작성 진입점이다. 규칙은 [21번](21-coding-conventions.md), package/file 분리는
[22번](22-package-organization.md)을 따른다. 예제와 실제 구현을 구분하고 현재 context 계약의 불변식·
정밀도·lifecycle·wire/ACK를 우선한다. 실험·부분 예제를 production으로 그대로 복사하지 않는다.

## 예제 읽기 순서

| 문서 | 확인할 코드·판단 |
|---|---|
| [Domain 상세 예제](recipes/domain.md) | New/Restore/private validate·VO·getter·실패 원자성·Snapshot·event copy/clear |
| [Application/Adapter 예제](recipes/application-adapters.md) | 기능별 Port·작은 Tx 함수·service constructor·Row Mapper·HTTP·Worker·조립 |
| [21번 공통 작성 규칙](21-coding-conventions.md) | 필수/조건부 함수·검증 책임·Kotlin 부모 클래스와 Go 합성·이벤트와 commit |
| [22번 패키지 기준](22-package-organization.md) | 응집성·파일/패키지 분리·역할별 Port/구현별 Adapter·리뷰 신호 |
| [23번 Reader/Store](23-reader-store-contracts.md) | 조회/변경·version/no-op/CAS·retry·client version gate |
| [24번 오류](24-error-contracts.md) | 계층·발생 경로·메시지·원인·panic/취소·완전한 오류 타입 예제 |
| [25번 시간/값](25-time-values-null.md) | clock·precision·NULL·세 상태·decimal/JSON |
| [26번 테스트/문서](26-test-reference-docs.md) | 계층별 검사·표준 예제·상태와 증적 |

Domain 예제의 fenced block 하나는 독립 컴파일 가능한 **Book 부분 모델**이다. 실제 product/owner/Guard/
lifecycle 모델은 생략했으며 Rename/event/version schema나 새로운 외부 API를 채택하지 않는다.
Application/Adapter 단편은 실제 부품의 연결을 설명하는 pseudocode로 미구현 helper/필드가 있다.
완전한 서비스 코드를 제공한 것으로 보고 HTTP에 mount하지 않는다.

## 최소 작성 순서

1. 정본 불변식·상태·권한·wire·저장 원자성 확인. read projection인지 mutable Aggregate인지 정한다.
2. 같은 package에서 New/Restore/validate·값 getter·업무 전이를 구성하고 잘못된 상태를 거절한다.
3. 소비자 기능별 Command/Result와 필요한 outbound 능력을 정의한다. interface/함수는 실제 필요에 맞춘다.
4. application이 순서·권한/Guard·작업별 Tx를 소유하고 adapter가 SDK/SQL/wire 변환을 담당하게 연결한다.
5. module.go/bootstrap이 구체 자원과 기능을 연결한다. 실제 실패 시나리오와 import/수명 검사를 수행한다.

생성자는 `book.New`, 신규 업무는 `CreateBook`, 저장 상태 재구성은 `book.Restore`처럼 구분한다.
메모리 event queue를 비우는 것과 durable Outbox를 commit하는 것은 별개다. 같은 Tx에 필요한 저장을
완료하고 commit을 확인한 후 queue를 비우거나 instance를 폐기한다. DB rollback은 Go 객체를 되돌리지 않는다.

## 현재 실제 코드

- [domain access policy](../../internal/modules/tradingrecord/ownerread/internal/domain/book_scope.go): 현재 BookScope. 완전한 쓰기 Aggregate는 아니다.
- [module.New/Bind](../../internal/modules/tradingrecord/module.go): 공개 composition과 Tx별 조립.
- [Account 단건](../../internal/modules/tradingrecord/ownerread/internal/application/account/get.go)·[Book 단건](../../internal/modules/tradingrecord/ownerread/internal/application/book/get.go): owner/parent/current Guard 검증.
- [PostgreSQL reader](../../internal/modules/tradingrecord/ownerread/internal/adapter/postgres/reader.go): 단일 statement snapshot·typed bigint 보존.
- [bootstrap](../../internal/bootstrap/ownerqueries.go): Runner의 확정 결과 이후 반환.
- [database Runner](../../internal/platform/database/runner.go): 수명·cleanup·UNKNOWN 처리.

기존 reader 경로의 persistence→postgres 정리는 별도 코드 변경이다. 이 문서의 목표 이름과 실제 경로를
섞지 않는다. auth/authority·ACK 초안과 migration baseline이 미확정인 상태에서 해당 route/쓰기 구현을
완료했다고 표시하지 않는다. 검증 범위는 [리뷰 기록](../../engineering/CODING_CONVENTIONS_REVIEW.md)에 남긴다.

## 첫 write 모델 예

[27번](27-account-book-models.md)의 New/Restore/Rename/Snapshot은 실제 코드다. Account/Book의 필드·
시간/NULL·복사·오류 의미를 설명하며 현재 Store/공개 생성 endpoint가 있다는 뜻은 아니다.
