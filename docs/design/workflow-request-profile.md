# 재처리 요청 profile — ADR-082 적용 경계

상태: **제품 정책 채택·Go 적용 전**, 2026-11-16. Context [ADR-082](https://github.com/refinvest-dev/context/blob/a3b474524c5b17152f8463005dc08147bc374b11/docs/DECISIONS.md#adr-082--reprocessing-request-validation-profile)·
[정본](https://github.com/refinvest-dev/context/blob/a3b474524c5b17152f8463005dc08147bc374b11/docs/TRADING_REVIEW_REPROCESSING_REQUEST_PROFILE.md)의 고정 commit `a3b474524c5b17152f8463005dc08147bc374b11`을 따른다. 수치/원칙을 재승인하지 않는다.
[후속 wire 적용 지도](workflow-request-wire-contract.md)에서 endpoint 고정 profile·request-local schema·오류/중계·consumer 수용 계약을 설계 확정했다. Context DRAFT YAML/정적 검사는 갱신했고 실제 Go runtime/SQL·consumer 구현/수용은 남아 있다.
ADR-080/081·다른 후보/기술 SQL 계획은 각 상태를 유지한다. 아래는 제품 정책 복제가 아닌 Go 계층별 적용 경계다.

## 채택한 내용과 Go 책임

| 채택 내용 | Go에서 지킬 것 |
|---|---|
| 새 재처리 전용 versioned profile의 closed nested·명시 동적 map | 기존 shared/legacy/원 receipt codec에 새 closed schema를 소급하지 않음. 추가 값을 조용히 버리지 않음 |
| 무손실/strict·presence | escaped member 이름 중복·UTF-8·정수/타입·금지 null을 bounded하게 검증. 임의 coercion/default/trim 금지 |
| Config 시각 UTC T/Z·0 fraction 생략/비영6자리 | 원 Config를 time.Parse/UTC/Format으로 자동 재작성하지 않음. 수용한 원 표기와 hash/Compute identity 전체 왕복 검증 |
| body1,048,576bytes·container depth16 | 실제 수신 octets·공백/escape 포함. root1/object·array +1. Content-Length만 신뢰하지 않음 |
| resource/version/digest/동적 key256UTF8 bytes·zone128·terms4096 | 각 grammar·VersionIdentifier200자와 전체 예산의 교집합. exact Target/terms를 잘라 맞추지 않음 |
| int32 storage-driven 제품 상한 배제 | 기존 양수/JSON·hash 안전 범위 유지. wire integer를 float64/coercion으로 잃지 않음 |
| Content-Encoding 생략/identity만 | 압축/chain을 자동 해제·fallback하지 않음. 미지원415·본문 초과413·형식/필드/깊이/개수400 |
| 형식/자원 거절은 새 admission 아님 | 이 거절로 Run/receipt를 만들거나 원 key를 해제하지 않음. business410/422·RecordedFailure/No-Run은 기존 계약대로 |

API의 req/res DTO·Application의 Command/Query/Result·Domain/View·저장 envelope는 별도다. 작은 실제 소비자 interface/함수 주입과 기존 Reader/Store·Tx-bound 경계를 유지한다.
public/internal 중계 경로·request profile·저장 codec/crypto epoch·인증 profile을 namespace 분할로 쓰지 않는다.
기존 key/receipt replay는 현재 authority/Guard와 원 profile/decision을 따른다. 이번 요청 거절/timeout은 이전 시도의 rollback 증거가 아니다.

## 계층별 설계·검증 경계

| 계층/소비자 | 남은 작업 |
|---|---|
| inbound HTTP/Core·Gateway | 실제 profile 식별/선택·bounded read/token validation·header/encoding·400/413/415 safe code/trace/cache/복합 오류 우선순위를 계약대로 연결 |
| application | 형식 검증을 통과한 typed intent와 확인 facts/decision 분리. 원 receipt/현재 Run View·동일 key 비교·UNKNOWN 복구 의미 유지 |
| domain | 순수 New/Restore/private validate·업무 의미/상태 전이. JSON/HTTP/SDK/clock default 없이 typed 값 수용 |
| Compute adapter | producer/DTO/hash·inputIdentity/fingerprint가 보존되는 canonical 입력/반례를 실제 소비자에서 검증. legacy/원 hash를 바꾸지 않음 |
| persistence/crypto | 원 profile/descriptor/presence·동수명 필수 witness 보존. 1MiB를 암호문/원장 전체/각 witness의 DB CHECK로 그대로 복사하지 않음 |
| configuration/operations | profile 상한을 환경마다 임의 변경하지 않음. 실제 caller/legacy가 제한을 넘으면 활성화를 중단하고 명시 계약 변경 |

wire 식별자·error literal·접수 schema/consumer 계약의 상세 설계는 [후속 지도](workflow-request-wire-contract.md)로 확정했다. decoder/메모리/HTTP·same-key/삭제/UNKNOWN과 실제 consumer 구현 수용은 남아 있다.
수치가 채택됐다는 이유로 caller inventory·전체 DTO/hash 왕복·실제 수용 검증을 생략하지 않는다. 정책 미채택과 검증 미완료를 혼동하지 않는다.
기존 WR/WF/WUC/WFP/TR-ACC 분류를 재사용하며 이번 문서에서 새 public 시나리오 ID·Run 상태·endpoint를 만들지 않는다.

## 자료와 이력

- [source/hash·DTO 리뷰](workflow-request-profile-review.md)·[예산 조합 관측](workflow-request-budget-review.md)은 채택 전 조사 이력이다.
- [receipt 저장 경계](workflow-receipt-storage/contract-boundaries.md)·[legacy/codec](workflow-receipt-storage/legacy-and-codec.md)은 실제 저장/원 profile 보존 조건이다.
- [SQL 검증 계획](workflow-receipt-storage/sql-verification-plan.md)은 별도 미구현/미실행 기술 범위다. 이번 정책 문서 작업으로 SQL 실행을 승인/수행하지 않았다.
- [준비도](../../engineering/DESIGN_READINESS.md)·[채택 검토 기록](../../engineering/WORKFLOW_REQUEST_PROFILE_ADOPTION_REVIEW.md)에서 현재 결정과 미실행 범위를 구분한다.
