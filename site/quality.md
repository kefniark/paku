# Quality

Paku averaged 4.80 out of 5 across 122 excerpts, compared with 4.88 for QOA. A perceptual model estimated these scores from the original and decoded audio.

## Paku versus QOA

We counted a draw when the estimated mean opinion scores (MOS) were within 0.20 points of each other. Larger differences count as a win for the higher score.

| Result for Paku | Clips | Share |
|---|---:|---:|
| Clear win | 2 | 1.6% |
| Draw | 106 | 86.9% |
| Clear loss | 14 | 11.5% |

> The 0.20 margin is a reporting choice. Only a controlled listening test could establish whether people hear a difference or prefer one codec.

## Where quality drops

Paku scored at least 4 on 120 of the 122 excerpts. Sustained vocals and ringing instruments exposed some of the largest gaps. The coin drop was difficult for both codecs.

| Excerpt | Paku | QOA |
|---|---:|---:|
| Tenor | 3.73 | 4.44 |
| Coin drop | 3.97 | 3.97 |
| Tubular bells | 4.05 | 4.53 |
| Soprano | 4.11 | 4.64 |
| Triangle roll | 4.30 | 4.24 |

A short artifact can disappear in the average for a whole clip. The [benchmark](benchmark.md#perceptual-scoring) can also report the worst 200 ms of each recording.

## How we scored it

We selected the highest-energy second of each [recording](https://github.com/kefniark/paku/blob/main/bench/suite.csv), or the entire sound if shorter. Each encoder received the same PCM at the original sample rate. The comparison used the standard Paku encoder and greedy QOA.

For scoring, we resampled the reference and both decoded signals to 48 kHz, applying the same gain when needed. We averaged Zimtohrli distances across channels before converting the result to estimated MOS with Zimtohrli 0.2.1.post1. Each clip contributed equally to the mean.

These recordings also informed encoder tuning. The results describe this set of sounds and may differ on a new sound bank.
