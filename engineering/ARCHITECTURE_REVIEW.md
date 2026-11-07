# 1~3단계 아키텍처 상세 리뷰

리뷰일: 2026-11-06. 대상은 Go 아키텍처·agent/이관 문서, context ADR-072/서비스 경계/API/
Persistence/Versioning/Acceptance 및 기존 Core 저장 근거다. static source review이며 runtime
안전성 검증을 완료했다는 의미가 아니다. 아래 심각도는 문서를 그대로 구현했을 때의 영향이다.

## 발견 사항과 처리

| ID | 심각도 | 발견/영향 | 처리·근거 |
|---|---|---|---|
| R01 | 높음 | ACTIVE Guard 일괄 적용은 삭제 이후 purge/ACK도 막아 삭제가 끝나지 않음 | normal/control 권한 분리, 05/06/12/13 수정. Core V5 ACK table은 purge 후 보존 의도를 명시 |
| R02 | 높음 | 일부 표가 모든 재처리를 R2+A2 생성으로 일반화 | 요청 유형별 child와 복합 원자 공개 구분, 06/12/13 수정. context Versioning/Acceptance의 분석만 재실행 사례 유지 |
| R03 | 높음 | ACCEPTED Session 기반 재처리에 일반 normalization 전이를 재사용할 위험 | Session 상태 보존·child identity/constraint gate 명시. 06/12 수정. 정확한 schema/state는 정본 대조 후 확정 |
| R04 | 중간 | ACK 문서의 과거 미확정 문구와 최신 금지 판단 병존 | 05와 루트 지도에서 staging 조기 PERSISTED 금지로 통일. 늦은 ACK/TTL 복구만 열린 gate |
| R05 | 중간 | 공개 Revision projection/Store 복원이 무제한 배열 로딩으로 해석 가능 | 02/12에 descriptor+bounded reader와 ownership/pin 규칙 명시 |
| R06 | 중간 | 멱등 fingerprint에 새 default/token이 섞이면 같은 요청이 충돌/재접수될 수 있음 | 04에 stable semantic 입력과 replay/admission 구분, 내부 인증 오류 public mapping gate 명시 |
| R07 | 높음 | 공유 PostgreSQL restore를 Go 단독 rollback으로 해석할 수 있음 | DB 인계에 다른 소유 서비스·FK/history/object를 포함한 복구 범위 조건 추가 |
| R08 | 낮음 | 루트 지도는 3단계를 다음 작업으로, 하단은 이미 작성한 것으로 설명. 설계/실행 단계 번호 혼동 | 루트 상태표와 이관 실행 순서 제목 정리, API/Worker/DB/Object 흐름 그림 수정 |
| R09 | 중간 | Tx-bound callback 밖 사용과 commit UNKNOWN 분류를 언어가 보장한다고 오해 가능 | 03에 runtime 수명 검사와 명시 실패/불명확 결과 분리·cleanup 책임 추가 |

R01/R07은 기존 제품 정책을 바꾼 것이 아니라 삭제 완료/공유 DB 소유권을 보존하도록 구현 해석을
명확히 한 것이다. R02/R03도 새 상태나 endpoint를 도입하지 않는다. 정본의 계산·wire·hash는 유지한다.

## 문서별 검토 범위

| 문서 | 검토 축 | 결과 |
|---|---|---|
| AGENTS/README/docs README | 정본 경로·권한·미구축 표시 | 유지, runtime 완료와 구분됨 |
| ARCHITECTURE | 지도·호출 방향·단계 상태 | R04/R08 수정 |
| 01 structure | nested internal·Go package·계층 | 유지, compiler와 import 검사 구분 |
| 02 domain/contracts | 소유권·DTO/Facade·포인터·Guard | R05 수정, exact pointer 경합은 gate |
| 03 transactions | 3대안·패키지 예외·취소/panic/unknown | R09 수정, 방식 선택 전 실험 유지 |
| 04 api/security | 위임 신뢰·owner chain·멱등성·오류 | R06 수정, claim/TTL/철회/wire는 gate |
| 05 runtime | request/Run/lease·ACK·stream | R01/R04 수정 |
| 06 lifecycle | scope/generation·삭제·재처리 | R01/R02/R03 수정 |
| 07 recipes | 예제/실행 코드 구분·zero value·DI | 유지, 불완전 단편은 컴파일 완료 증거로 사용하지 않음 |
| 08 enforcement | 테스트 명세와 실행 증거 | 리뷰 회귀 시나리오 추가 |
| 09 composition | 생성/종료·API/Worker·공유 자원 | 유지, join 이후 pool 종료 |
| 10 dependencies | import 규칙·직접 주입·contract 예외 | 유지, explicit Tx scope 예외는 미승인 |
| 11 Go design | interface·zero value·copy·context·오류·stream | 유지, shared context가 Tx 동시 안전을 의미하지 않음 |
| 12 persistence | aggregate vs table·publication·staging | R01/R02/R03/R05 수정 |
| 13 locking | parent 순서·count·queue inversion | R01/R02 수정, 실제 lock mode/order는 gate |
| Core inventory/JSON | source SHA·migration/FK·누락 기능 | 역사적 snapshot으로 유지, 실제 catalog 주장 없음 |
| DATABASE_HANDOVER | authority·Member 제외·복구 범위 | R07 수정 |
| MIGRATION_PLAN | 설계 단계 vs 실행 순서·누락 gate | R08 수정, 리뷰 링크 연결 |
| Git workflow/PR template | scope·개발 브랜치 제안·본문 규칙 | 유지, develop은 확정 운영으로 승격하지 않음 |
| context ADR/서비스 경계/API/Persistence | 우선순위·역할 대응·기존 wire 보존 | 이번 리뷰에서 계약 변경 없음 |
| integration Go 준비 | 경로·소유권·실행 증적 | 후속 도구/검증 목록 유지, 링크 경로 명확화 |

## 남은 구현 전 gate

| Gate | 미확정 내용 | 완료 증거/소유 위치 |
|---|---|---|
| G01 | Tx-bound 구현 방향/production 적합성 | [ADR-0001](../docs/adr/0001-transaction-bound-capabilities.md) 채택·[장애/DB retry](TRANSACTION_RECOVERY_SPIKE.md) 검증. production 포팅·환경 검증은 남음 |
| G02 | 상위/하위 scope lock mode·전체 write/purge 참여·count 집합 | [Account/Book](SCOPE_GUARD_SPIKE.md)·[Session/Artifact/queue](INPUT_QUEUE_SPIKE.md) 표본 검증. 실제 전체 경로·Raw scope 매핑·queue별 충돌은 남음 |
| G03 | Analysis pointer 순서/과거 Revision 분석·재처리 child Run/Session | context 의미 대조·필요 시 정본 변경 후 Go schema/테스트 |
| G04 | 복합 staging·최종 공개를 기다리는 ACK/TTL·실패/취소 결과 정리 | context Compute/lifecycle 계약과 E2E |
| G05 | 위임 claim·key rotation/철회·Member 연계·내부/공개 오류 mapping | context 보안/API/OpenAPI |
| G06 | migration authority·실제 DB/history/FK·restore 범위 | DB read-only evidence와 integration 리허설 |

정의만으로 G01~G06을 통과했다고 표시하지 않는다. ACK disposition 추가, Session 되돌림,
Book 전체 generation 증가 같은 편의 구현으로 미정 계약을 대체하지 않는다.

## 검증 범위

문서의 로컬 링크·코드 블록·공백, source 링크·기존 Acceptance ID, source inventory digest와
변경 경로를 검사한다. 실제 DB·Go compiler/race·Worker·migration replay·E2E 검증은 수행하지 않았다.

## ACK 정책 초안 진행

context ADR-073에서 제한된 발행 판단 창과 custody protocol 대안을 검토 중이다.
채택 전에는 기존 계약을 적용하며 G04는 열린 상태다. [소스 대조와 후속 검증](REPROCESSING_ACK_REVIEW.md)을 참조한다.
