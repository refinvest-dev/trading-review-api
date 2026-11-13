# Workflow 삭제 저장·Tx·checkpoint 검토 기록

상태: **구현 전 문서/source 리뷰**, 2026-11-13.
기준은 Go `4ff2ed75cee63f7eb0f2303d08ba59e500a4eb57`, Context `242777a5a4b5586105a909d0f0b9cd3722e9fdfa`, Core `3eb596eda23c94ec883ade2b34f694988d364b6a`, Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963`, integration `171834cce4e42ed2fe6e3960d3849f8a37522c1c`, Web `9354dfe321ee8543c10e0914249f06d6643ca6db`다.
[상세 설계](../docs/design/workflow-deletion-storage/README.md)·[source/수용 연결](../docs/design/workflow-deletion-storage/review-and-acceptance.md)을 함께 읽는다.

## 범위와 결과

WUC-01~04를 여섯 문서로 상세화했다. 제품 정본은 Context, Record DeletionRequest·Analysis checkpoint가 상태를 소유하고
Workflow는 참여 capability와 단계/Tx만 조율한다. 별도 Workflow Aggregate·진행 table·engine을 추가하지 않는다.

- 접수의 원 namespace/Guard·일곱 count·checklist·복구 가능한 closure·양 모듈 intent/mapping 원자 경계를 정의했다.
- count/논리 closure/실행 workset의 고정·보완 의미와 private/provenance membership·legacy 손상을 구분했다.
- queue-only claim→parent-first plan→Tx 밖 I/O→fresh finish, component 증거·CAS/UNKNOWN·진행/완료/실패를 연결했다.
- 공통 graph의 삭제 control rank 후보와 writer/FK/unique·실제 검증 필요성을 명시했다. physical SQL 검증 결과는 아니다.
- Root 이후 carrier·child coverage/remediation·shared resource reservation·수명/restore를 상세화했다.
- source 12건과 기존 Acceptance/기술 계획을 연결했다. 새 semantic 테스트 namespace를 복제하지 않았다.

DSD-R01~12는 실제 소스의 책임/제약 관측이다. Core count의 미구현 모듈 기본 0·Session FK 경유 Revision,
claim-time workset capture·scope-based checklist·Session task 기반 overlap·V14 partial unique/remediation·V17 historical count를
Go의 완전한 업무 지원으로 포팅하지 않는다. source 차이를 runtime 장애 재현으로 기록하지 않는다.
Normalization의 exact ABSENT/Run fence와 Analytics의 부재 계약 공백·유한 receipt 수명도 별도 조건으로 유지한다.

## 선행 상태와 전파 한계

조사 시 [Context #64](https://github.com/refinvest-dev/context/pull/64)·[Go #56](https://github.com/refinvest-dev/trading-review-api/pull/56)의
병합·각 정확 PR head CI 성공을 재확인했다. 두 main도 위 pin과 같으며 다음 main CI가 성공했다.

- [Context contract impact](https://github.com/refinvest-dev/context/actions/runs/43149802466)·[Analytics contract](https://github.com/refinvest-dev/context/actions/runs/43149802413)
- [Go verification](https://github.com/refinvest-dev/trading-review-api/actions/runs/43149854213)

[Core snapshot #131](https://github.com/refinvest-dev/core-api/pull/131)은 Context `242777a5a4b5586105a909d0f0b9cd3722e9fdfa` 전파용으로 조사 시 open이다.
최신 cross-repository sync/smoke·배포/실제 데이터 인계를 수행했다고 하지 않는다. snapshot 미병합은 새 Go 문서 작성의 blocker가 아니다.
이번은 Go 문서만 변경하며 Context 계약/fixture·Core/Compute/Web/integration source·DB/environment를 변경하지 않는다.
ADR-079/WP01~04·ADR-073·AP01~06·삭제 control DRAFT는 merge/CI 성공 뒤에도 미채택이다.

## 검사와 미실행

로컬에서 전체 Markdown 171개·상대 링크 1066개, 변경 문서 상대 링크 325개·anchor 7개·고정 source 경로 42개를 확인했다.
fence/공백·허용 변경 범위와 사용자/환경 파일 20개 hash 보존 검사도 통과했다. 고정 source 존재 확인은 semantic 실행 검증이 아니다.
결과는 로컬 `deletion-storage-verification.json`, commit/PR/CI 기록에 분리하며 실제 PR head CI를 확인한다.
로컬 helper·검사 기록은 integration의 ignored 작업 자료이며 제품 정본/장기 증적 저장소로 커밋하지 않는다.

새 업무 Go Store/Use Case/API/Worker·migration·SQL/DDL/EXPLAIN·전체 writer 경합·UNKNOWN/expiry 장애·
Analytics actual absence·backend incarnation/late write·HTTP/JWT/authority·operator/Member cascade·부하/Worker join·
운영 DB history/ID/backup restore·단일 writer 인계·업무 E2E와 위 semantic assertion은 미실행이다.
기존 Go technical/Tx CI 성공을 새 삭제 업무 수용 성공으로 승계하지 않는다.

## 다음 작업

복합 재처리 저장/Tx·실행 단계에서 WUC-05/08~12·child intent/BindOnce·private R2/A2·최종 공개/실패/취소·UNKNOWN/ACK를 구체화한다.
이번 삭제 graph 후보의 ReprocessingRun/control 교차 rank와 shared resource/실제 부재 조건을 함께 검토한다.
이후 Port/SQL 후보·전체 통합 리뷰를 수행하며 명시한 범위 없이 업무 구현 단계로 자동 전환하지 않는다.
