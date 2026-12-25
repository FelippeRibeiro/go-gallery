package s3client

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/google/uuid"
)

const BucketName = "go-gallery"

// PublicEndpoint retorna o endpoint usado nas URLs públicas entregues ao
// navegador. Dentro do Docker o SDK fala com o MinIO via rede interna
// (S3_ENDPOINT=http://minio:9000), mas o navegador só alcança o host —
// S3_PUBLIC_ENDPOINT permite separar os dois; sem ela, vale o S3_ENDPOINT.
func PublicEndpoint() string {
	if ep := os.Getenv("S3_PUBLIC_ENDPOINT"); ep != "" {
		return ep
	}
	ep := os.Getenv("S3_ENDPOINT")
	if ep == "" {
		return "http://localhost:9000"
	}
	return ep
}

func EnsureBucket(ctx context.Context) error {
	client := ObterS3Client()
	_, err := client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(BucketName)})
	if err == nil {
		return nil
	}
	_, err = client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(BucketName)})
	return err
}

// cacheControlPublico define o cache dos objetos públicos. Previews têm um UUID na
// key e nunca mudam. Capa e avatar são regravados na mesma key: o navegador guarda
// a cópia, mas confirma pelo ETag antes de usar (304 sem corpo se não mudou).
func cacheControlPublico(key string) string {
	if b := path.Base(key); strings.HasPrefix(b, "preview") || strings.HasPrefix(b, "logo-") {
		return "public, max-age=31536000, immutable"
	}
	return "public, no-cache"
}

func UploadPublic(ctx context.Context, key string, body []byte, contentType string) error {
	_, err := ObterS3Client().PutObject(ctx, &s3.PutObjectInput{
		Bucket:       aws.String(BucketName),
		Key:          aws.String(key),
		Body:         bytes.NewReader(body),
		ContentType:  aws.String(contentType),
		CacheControl: aws.String(cacheControlPublico(key)),
		ACL:          types.ObjectCannedACLPublicRead,
	})
	return err
}

func UploadPrivate(ctx context.Context, key string, body []byte, contentType string) error {
	_, err := ObterS3Client().PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(BucketName),
		Key:         aws.String(key),
		Body:        bytes.NewReader(body),
		ContentType: aws.String(contentType),
		ACL:         types.ObjectCannedACLPrivate,
	})
	return err
}

// ObjectURL returns the public URL for a given S3 key.
func ObjectURL(key string) string {
	return fmt.Sprintf("%s/%s/%s", PublicEndpoint(), BucketName, key)
}

// PublicURL builds the public URL from a value stored in the database.
// O banco guarda apenas a key (path). Esta função monta a URL no momento da
// leitura com o S3_ENDPOINT atual. É tolerante a valores legados que já
// contenham a URL completa (normaliza para a key antes de remontar).
func PublicURL(keyOrURL string) string {
	if keyOrURL == "" {
		return ""
	}
	return ObjectURL(KeyFromURL(keyOrURL))
}

// AlbumPhotoKeys returns the S3 keys for a photo within an album.
// Structure: albums/{albumID}/original-{photoID}.{ext}
//
//	albums/{albumID}/preview-{photoID}.jpg
func AlbumPhotoKeys(albumID int64, photoID, ext string) (originalKey, previewKey string) {
	originalKey = fmt.Sprintf("albums/%d/original-%s.%s", albumID, photoID, ext)
	previewKey = fmt.Sprintf("albums/%d/preview-%s.jpg", albumID, photoID)
	return
}

// DeleteObject removes an object from S3. Errors are silently ignored if the key doesn't exist.
func DeleteObject(ctx context.Context, key string) error {
	_, err := ObterS3Client().DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(BucketName),
		Key:    aws.String(key),
	})
	return err
}

// NovaCapaKey gera a key de uma capa. A parte aleatória impede que alguém
// descubra a capa de um álbum privado a partir do ID, que é sequencial.
func NovaCapaKey(albumID int64) string {
	return fmt.Sprintf("albums/%d/cover-%s.jpg", albumID, uuid.NewString())
}

// CapaAntiga informa se a key é do formato antigo (cover.jpg), adivinhável.
func CapaAntiga(key string) bool { return strings.HasSuffix(key, "/cover.jpg") }

// CopiarPublico copia um objeto do bucket para outra key.
func CopiarPublico(ctx context.Context, origem, destino string) error {
	_, err := ObterS3Client().CopyObject(ctx, &s3.CopyObjectInput{
		Bucket:     aws.String(BucketName),
		CopySource: aws.String(BucketName + "/" + origem),
		Key:        aws.String(destino),
		ACL:        types.ObjectCannedACLPublicRead,
	})
	return err
}

// KeyFromURL extracts the S3 object key from a stored value.
// Aceita tanto uma key pura quanto uma URL completa (legado), sendo
// independente do endpoint atual.
func KeyFromURL(value string) string {
	if !strings.Contains(value, "://") {
		return value
	}
	marker := "/" + BucketName + "/"
	if idx := strings.Index(value, marker); idx != -1 {
		return value[idx+len(marker):]
	}
	return value
}

// GetObject abre um objeto do S3 para streaming (originais privados baixados
// através do backend). O chamador deve fechar o body.
func GetObject(ctx context.Context, key string) (body io.ReadCloser, contentType string, contentLength int64, err error) {
	out, err := ObterS3Client().GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(BucketName),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, "", 0, err
	}
	if out.ContentType != nil {
		contentType = *out.ContentType
	}
	if out.ContentLength != nil {
		contentLength = *out.ContentLength
	}
	return out.Body, contentType, contentLength, nil
}

// PresignGetObject generates a pre-signed GET URL for a private S3 object.
func PresignGetObject(ctx context.Context, key string, expires time.Duration) (string, error) {
	presignClient := s3.NewPresignClient(ObterS3Client())
	req, err := presignClient.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(BucketName),
		Key:    aws.String(key),
	}, s3.WithPresignExpires(expires))
	if err != nil {
		return "", err
	}
	return req.URL, nil
}

// EnsurePublicReadPolicy sets a bucket policy allowing public GET on preview and cover files.
func EnsurePublicReadPolicy(ctx context.Context) error {
	policy := `{
		"Version": "2012-10-17",
		"Statement": [{
			"Effect": "Allow",
			"Principal": {"AWS": ["*"]},
			"Action": ["s3:GetObject"],
			"Resource": [
				"arn:aws:s3:::go-gallery/albums/*/preview-*.jpg",
				"arn:aws:s3:::go-gallery/albums/*/cover-*.jpg",
				"arn:aws:s3:::go-gallery/profiles/*/avatar.jpg",
				"arn:aws:s3:::go-gallery/marca/logo-*.png"
			]
		}]
	}`
	_, err := ObterS3Client().PutBucketPolicy(ctx, &s3.PutBucketPolicyInput{
		Bucket: aws.String(BucketName),
		Policy: aws.String(policy),
	})
	return err
}

// Tamanho devolve quantos bytes o objeto ocupa.
func Tamanho(ctx context.Context, key string) (int64, error) {
	out, err := ObterS3Client().HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(BucketName), Key: aws.String(key)})
	if err != nil {
		return 0, err
	}
	return aws.ToInt64(out.ContentLength), nil
}
