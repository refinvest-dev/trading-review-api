# Analysis 접수·입력 준비 저장 경계

상태: [저장 설계](README.md)의 후보. [AUC-01](../analysis-usecases/admission.md)과 정본 identity를 상세화한다.
AP01의 정확 projection·실패 재접수·publish 의도 충돌은 제품 미채택이며 SQL key 설계로 먼저 결정하지 않는다.

## 서로 다른 identity와 동등성

| identity | 저장/비교 목적 | 섞지 않을 값 |
|---|---|---|
| public owner+operationId+key | 요청 직렬화·최초 receipt replay | Revision/Book를 namespace에 붙여 같은 key 충돌을 우회하지 않음 |
| 원 request fingerprint | 요청 payload·최초 resolve/요청 의도의 exact 동등성 | trace·오늘 current VersionSet·새 생성 ID를 포함하지 않음 |
| analysisLogicalKey | 정본 canonical JSON 기반 active/success 유일성 | inputHash와 다름. ledgerRevisionId/publish flag를 임의 추가해 재hash하지 않음 |
| exact source binding | 실제 Revision/Book·manifest/supplement proof·처음 pin | 같은 content/hash라도 다른 Revision의 Run으로 재라벨하지 않음 |
| analysisInputHash | 두 Artifact stable identity·Config·전체 VersionSet·capability | locator/expiry·job/Run/attempt·generation은 정본 projection 밖 |
| Compute create/grant key | 각각의 durable 외부 intent/replay | public key·lease token·grant revision을 서로 대신하지 않음 |

logical key 예시와 실제 VersionSet/hash projection의 표기 차이는 AP01/AR-G01에서 확정해야 한다.
physical unique index를 만들기 위해 원 hash 입력을 조용히 바꾸지 않는다. 같은 key의 omitted/null/명시 VersionSet는
원 resolve receipt와 채택한 요청 동등성으로 비교한다. replay에서 current registry를 다시 선택하지 않는다.
동일 key terminal FAILED는 원 Run replay다. 새 key 아래 FAILED logical claim을 다시 실행하는 정책도 별도 채택 대상이다.

## 짧은 admission Tx

1. inbound에서 service/서명 위임·operation·현재 Member authority와 strict request를 검증한다. owner 문자열은 인증 증명이 아니다.
2. Record 공개 capability로 owner/Account/Book·published Revision/V2 eligibility를 확인한다. V1/legacy·proof 없음은
   `ANALYTICS_INPUT_UNAVAILABLE`로 Run/Artifact/Dispatch 이전 거절한다. valid zero-unit V2와 supplement 부재를 구분한다.
3. 원 request receipt가 있으면 처음 config/version/publish/source 의도를 복구한다. 신규일 때만 exact current를 resolve하고 Config/hash를 검증한다.
   외부 registry/authority 호출은 Tx 밖이다. 비잠금 preflight의 DTO는 최종 권위가 아니며 같은 Tx에서 현재 Guard/proof를 재확인한다.
4. 새 RunID는 business Tx 밖에서 발급한다. 접수되지 않은 ID gap은 허용하되 node 배타/재기동·legacy 인계 gate를 유지한다.
5. 같은 Tx에서 request namespace fence→검증 carrier/parent→현재 Guard→원 claim 동등성/논리 claim을 판정한다.
   New면 immutable source/config/version/policy·Run PENDING/QUEUED·preparation intent/Dispatch·request/logical mapping을 함께 저장한다.
6. New/Replay/Existing receipt를 반환하되 callback 안의 receipt는 commit 증명이 아니다. commit 후 현재 Guard 아래 full Run 응답을 조립한다.
   Worker가 이미 진전한 상태도 원 Run이다. 응답 유실/조회 실패를 rollback이나 새 접수 허가로 해석하지 않는다.

최초 접수에서 two-input binding absent는 **명시 preparation pending**이다. 빈 hash/가짜 reference/절반 binding을 저장하지 않는다.
PENDING 내부 preparation checkpoint를 새 public PREPARING enum으로 노출하지 않는다.
Run PENDING만 Insert하고 Dispatch/mapping을 다른 Tx에서 만드는 경로는 금지한다.

## Worker 준비와 두 Artifact의 once-only binding

```text
영속 preparation claim -> COMMIT
Record 불변 source를 bounded export/spool -> 두 Artifact 생성·검증 (Storage는 DB Tx 밖)
current Guard/claim/source 재검증 -> 두 descriptor+inputIdentity/inputHash+adoption을 한 Tx로 고정
원 Compute create intent/key/grant·attempt 결속 -> COMMIT -> Compute 제출
```

Record export는 공개 LUC-05/06의 immutable source/ref·V2 supplement를 소비한다. DB cursor를 Storage writer callback에
그대로 물려 긴 business Tx를 유지하지 않는다. bounded DB page→local spool→외부 write로 분리하는 후보이며 각 read의 current Guard,
동일 Revision/manifest/content proof·정확 membership/count/순서·최종 bytes/hash closure를 확인한다.
page 간 source purge/차단·불완전 export는 즉시 실패/cleanup 대상이다. seal할 완전 source proof 없이 부분 파일을 채택하지 않는다.
spool/manifest 크기·동시 작업 수·quota·Close/join/암호화/정리 예산은 Worker 명세에서 실측·확정한다.

두 Artifact는 `ledgerRevisionContent`, `reconciliationManifest` 원 mediaType·stable reference·actual byte size/SHA를 가진다.
ledgerContentHash·manifestHash·Artifact SHA·analysisInputHash는 다른 projection이다. sourceScale·실제 fee/PnL 0·
supplement exact 1:1·source evidence와 정본 정렬을 보존한다. 누락된 필드/금액을 재계산하거나 채우지 않는다.
전체 두 descriptor와 canonical InputIdentity를 검증하고 Locator/expiry를 제거한 정본 projection에서 inputHash를 계산한다.
현재 Locator/expiry는 별도 grant intent이며 byte pin/reference를 변경하는 재bind가 아니다.

BindOnce는 현재 owner/data Guard·Run/source/config/version·preparation incarnation·claim/lease·expectedVersion을 대조한다.
둘 모두 없으면 함께 고정하고, 이미 있으면 전체 동일 tuple인 경우 원 receipt만 반환한다.
같은 Run에 다른 reference/bytes/hash를 덮거나 일부만 새로 만들지 않는다. create 이후 binding 변경은 허용하지 않는다.
원 create request/key와 input pair를 영속화하기 전 외부 Compute를 호출하지 않는다.
private R2는 일반 published source 경로로 준비하지 않고 Workflow/attempt/stage-bound prepared source 권위를 별도로 요구한다.

## crash·자원 채택·예산

| 장애 지점 | 복구 원칙 |
|---|---|
| 파일 생성 전/중간 실패 | 원 preparation intent·incarnation으로 재개/새 후보 생성. 부분 bytes를 채택하지 않음 |
| 첫 Artifact만 생성 후 종료 | 둘 모두 binding은 absent. 미채택 후보 ownership을 영속 기록하고 정리/재사용 여부 판정 |
| pair 저장 commit UNKNOWN | 원 Run/intent·fence/receipt로 조정. SELECT miss나 lease 만료만으로 orphan purge 금지 |
| old Worker가 lease 교체 뒤 완료 | 현재 claim/CAS가 adoption을 거절. 새 Worker 채택/공유 참조를 확인한 뒤 old 후보 정리 |
| shared/content-addressed 파일 정리 | immutable 참조·다른 Run 채택/active workspace·현재 cleanup 소유권 확인. reference count 읽기 0만으로 삭제하지 않음 |
| create/grant update 응답 유실 | 각각 원 exact request/key·expected grant revision/attempt로 복구. 원 stable pin은 유지 |

등록되지 않은 파일·cleanup intent 기록 전에 발생하는 crash를 다루는 스캔/intent naming·삭제 범위도 물리 설계에서 검증한다.
개별 Run cleanup이 Revision 공유 파일 전체를 지우지 않는다. Core local store의 revision-wide purge를 그대로 사용하지 않는다.
grant는 read-only·Run/job/role/attempt/generation·정본 TTL에 묶고 URL/DEK/token을 관측 데이터에 남기지 않는다.
삭제/폐기 control도 Root ACTIVE를 요구하는 정상 read와 다른 capability를 사용한다.

HTTP timeout/브라우저 abort와 durable 준비 작업 수명은 독립적이다. 준비 retry/deadline/cleanup budget은 아직 미확정이다.
Compute Job 생성부터의 24h retry cutoff를 Run.createdAt이나 준비 시작부터로 복사하지 않는다.
budget 없음이 무기한 staging/retry 허용이라는 뜻도 아니다. 구현 전에 정본 정책·운영 수치를 확정한다.
이미 commit된 Go admission 뒤 Compute capacity 503은 Worker backoff/복구 대상이며 최초 접수를 미접수로 바꾸지 않는다.
