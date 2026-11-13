# Workflow 재처리 저장·Tx·실행 단계 검토 기록

상태: **구현 전 문서/source 리뷰**, 2026-11-13.
Go `3c8dfc925cd52bdc7ec2be3edc7471664e805676`, Context `242777a5a4b5586105a909d0f0b9cd3722e9fdfa`, Core `3eb596eda23c94ec883ade2b34f694988d364b6a`, Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963`, integration `171834cce4e42ed2fe6e3960d3849f8a37522c1c`, Web `9354dfe321ee8543c10e0914249f06d6643ca6db` 기준이다.
[상세 설계](../docs/design/workflow-reprocessing-storage/README.md)·[source/수용 연결](../docs/design/workflow-reprocessing-storage/review-and-acceptance.md)을 함께 읽는다.

## 결과와 source 범위

WUC-05/08~12를 접수/identity·child 준비·Tx/공개·실패/취소/수명과 기존 수용 연결의 여섯 문서로 상세화했다.
Record ReprocessingRun·Analysis checkpoint가 상태를 소유하며 Workflow 자체 Aggregate/table/engine은 없다.

- request/logical/full binding·원 receipt와 WP02 durable rejection commit 뒤 오류 변환·WP03 explicit retry를 구분했다.
- accepted Session/ordinary unique를 유지하는 child intent·BindOnce·Record 공개 prepared-source와 stable R2→A2 binding을 명시했다.
- parent/child lease와 immutable prepared receipt를 분리했다. 준비 완료 child의 해제된 lease를 final Tx에서 계속 요구하지 않는다.
- logical fence→ReprocessingRun→AnalysisRun·삭제 control의 rank 확장 후보와 writer/FK/unique 검증 필요성을 기록했다.
- requested children·lineage/difference·허용 latest pair·parent/logical success·각 disposition/Outbox의 최종 단일 Tx를 정의했다.
- failure/cancel/DB-create-grant UNKNOWN·cleanup·고정 ACK·미채택 private 수명을 연결했다. 새 deadline/ACK/Compute purpose wire는 추가하지 않았다.

RSD-R01~12는 고정 source 대조다. Core domain/application에서 reprocessing은 count 참조만 관측됐으며
기존 V3 Session unique/ordinary publication·published V2 input builder/UUID/Storage I/O를 child runtime으로 포팅하지 않는다.
Compute의 raw normalization DTO·순수 reconstruction 함수·Finding disabled Analytics DTO는 각각 다른 지원 범위다.
관련 source 경로/grep 조사는 문서 설계 근거이며 실행 부재의 운영 감사·성능/장애 재현 결과는 아니다.
WP/LP/AP·결과 수명/삭제 control 후보는 계속 미채택이며 실제 child/Finding surface·Analytics absence가 지원됐다고 하지 않는다.

## 선행 상태와 전파

[Go #57](https://github.com/refinvest-dev/trading-review-api/pull/57)은 조사 시 병합됐고 정확 PR head CI와
[main CI](https://github.com/refinvest-dev/trading-review-api/actions/runs/43361137859)의 성공을 확인했다.
여섯 local HEAD는 조회한 remote main과 같았다. [Core snapshot #131](https://github.com/refinvest-dev/core-api/pull/131)은
Context `242777a5a4b5586105a909d0f0b9cd3722e9fdfa` 전파용 open 상태다. 이번에 snapshot apply·최신 cross-repository sync/smoke·배포/DB 인계를 수행하지 않았다.
이번 변경은 Go Markdown·agent 탐색 경로이며 Context active 계약/fixture·Core/Compute/Web/integration source·DB/environment를 변경하지 않는다.
기존 사용자 수정/untracked·환경 파일은 hash로 보존하고 credential·환경 값은 출력하지 않는다.

## 실제 검사와 미실행

로컬에서 전체 Markdown 178개·상대 링크 1109개, 변경 문서 상대 링크 356개·anchor 7개·고정 source 경로 50개 검사를 통과했다.
fence/공백·허용 변경 범위와 사용자/환경 파일 20개 hash 보존 검사도 통과했다. source 존재 확인은 semantic 동작 검증이 아니다.
검사 결과와 commit/PR/CI는 ignored 로컬 `reprocessing-storage-*.json`에 분리하며 실제 PR head CI를 확인한다.
local helper/검사 기록은 integration에 제품 정본을 복제해 관리하는 체계가 아니며 커밋하지 않는다.

새 semantic assertion·업무 Go Store/Use Case/HTTP/Worker·SQL/DDL/EXPLAIN·전체 writer/암묵 잠금 경합·
child profile/private read/grant·Finding-only·UNKNOWN/expiry 장애·actual absence·authority/consumer·부하/Worker join·
DB history/ID/backup restore·Core TR writer 인계·업무 E2E는 미실행이다.
기존 technical/Tx CI 성공을 새 재처리 업무 수용 성공으로 승계하지 않는다. 구조를 상세화한 사실은 복합 수명 정책의 성공 가능성 증거도 아니다.

## 다음 작업

삭제와 재처리 소비자 Port·typed receipt/오류·CAS·조건부 SQL/제약 후보·전체 writer graph를 상세화하고 통합 리뷰한다.
일반 Update/Save가 admission/child binding/terminal failure/cancel/publication을 우회하지 않도록 계약을 연결한다.
물리 검토와 제품 후보 채택·명시한 업무 구현 범위 전환은 별도다.
